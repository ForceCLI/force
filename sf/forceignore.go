package sf

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ForceCLI/force/lib"
)

// forceIgnore holds the patterns of a project's .forceignore file.  The
// patterns use .gitignore syntax and are relative to the project root.
type forceIgnore struct {
	root  string
	rules []ignoreRule
}

type ignoreRule struct {
	pattern *regexp.Regexp
	negate  bool
}

// defaultIgnorePatterns are the patterns sf applies in every project.
var defaultIgnorePatterns = []string{"**/*.dup", "**/.*", "**/package2-descriptor.json", "**/package2-manifest.json"}

// ignoreRuleFor converts a .gitignore pattern to a rule.  A pattern without
// a slash matches at any depth.  A match on a directory covers the files in
// it.
func ignoreRuleFor(line string) (ignoreRule, bool) {
	line = strings.TrimRight(line, " \t\r")
	if line == "" || strings.HasPrefix(line, "#") {
		return ignoreRule{}, false
	}
	rule := ignoreRule{}
	if strings.HasPrefix(line, "!") {
		rule.negate = true
		line = line[1:]
	}
	line = strings.TrimSuffix(strings.ReplaceAll(line, "\\", "/"), "/")
	anchored := strings.Contains(line, "/")
	line = strings.TrimPrefix(line, "/")
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(line); i++ {
		switch {
		case strings.HasPrefix(line[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(line[i:], "**"):
			b.WriteString(".*")
			i++
		case line[i] == '*':
			b.WriteString("[^/]*")
		case line[i] == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(line[i])))
		}
	}
	b.WriteString("(?:/.*)?$")
	pattern, err := regexp.Compile(b.String())
	if err != nil {
		return ignoreRule{}, false
	}
	rule.pattern = pattern
	return rule, true
}

// loadForceIgnore reads <root>/.forceignore.  The default patterns apply
// when the file does not exist.
func loadForceIgnore(root string) *forceIgnore {
	ignore := &forceIgnore{root: root}
	for _, pattern := range defaultIgnorePatterns {
		if rule, ok := ignoreRuleFor(pattern); ok {
			ignore.rules = append(ignore.rules, rule)
		}
	}
	file, err := os.Open(filepath.Join(root, ".forceignore"))
	if err != nil {
		return ignore
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if rule, ok := ignoreRuleFor(scanner.Text()); ok {
			ignore.rules = append(ignore.rules, rule)
		}
	}
	return ignore
}

// ignores reports whether the file at path is ignored.  The last matching
// rule decides.
func (f *forceIgnore) ignores(path string) bool {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(f.root, absolute)
	if err != nil || strings.HasPrefix(relative, "..") {
		return false
	}
	relative = filepath.ToSlash(relative)
	ignored := false
	for _, rule := range f.rules {
		if rule.pattern.MatchString(relative) {
			ignored = !rule.negate
		}
	}
	return ignored
}

// contentFileTypes maps the suffix of a content file to its metadata type,
// for the types whose components are a content file and a -meta.xml file
// named after it.
var contentFileTypes = map[string]string{
	".policy": "AccessControlPolicy", ".cls": "ApexClass", ".component": "ApexComponent", ".page": "ApexPage",
	".trigger": "ApexTrigger", ".crt": "Certificate", ".asset": "ContentAsset", ".dataPipeline": "DataPipeline",
	".dwl": "DataWeaveResource", ".model": "DiscoveryAIModel", ".story": "DiscoveryStory", ".dt": "DocumentTemplate",
	".geodata": "EclairGeoData", ".email": "EmailTemplate", ".inboundCertificate": "InboundCertificate",
	".networkBranding": "NetworkBranding", ".orchestration": "Orchestration", ".scf": "Scontrol", ".site": "SiteDotCom",
	".slackapp": "SlackApp", ".uiplugin": "UiPlugin", ".uiview": "UiViewDefinition", ".view": "ViewDefinition",
	".wcomp": "WaveComponent", ".wdash": "WaveDashboard", ".wdf": "WaveDataflow", ".wlens": "WaveLens", ".wdpr": "WaveRecipe",
}

// auraSuffixes are the suffixes of the file that an Aura bundle's -meta.xml
// file is named after.
var auraSuffixes = []string{".cmp", ".app", ".evt", ".intf", ".design", ".tokens"}

func isMetaFile(path string) bool {
	return strings.HasSuffix(path, "-meta.xml")
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// splitAtTypeDirectory splits the path of a source file into the directory
// that holds the metadata type directory, and the path from there, such as
// ["classes", "Greeter.cls"].  parts is nil when the file is not in a
// metadata type directory.
func (f *forceIgnore) splitAtTypeDirectory(path string) (parent string, parts []string) {
	relative, err := filepath.Rel(f.root, path)
	if err != nil {
		return "", nil
	}
	all := strings.Split(filepath.ToSlash(relative), "/")
	for i := 0; i < len(all)-1; i++ {
		if lib.IsMetadataDirectory(all[i]) {
			return filepath.Join(f.root, filepath.FromSlash(strings.Join(all[:i], "/"))), all[i:]
		}
	}
	return "", nil
}

// metaFileOf returns the path of the -meta.xml file that belongs to a
// content file.
func (f *forceIgnore) metaFileOf(path string) string {
	parent, parts := f.splitAtTypeDirectory(path)
	if len(parts) >= 2 {
		switch parts[0] {
		case "staticresources":
			name := parts[1]
			if len(parts) == 2 {
				name, _, _ = strings.Cut(name, ".")
			}
			return filepath.Join(parent, parts[0], name+".resource-meta.xml")
		case "documents":
			if named := strings.TrimSuffix(path, filepath.Ext(path)) + ".document-meta.xml"; isRegularFile(named) {
				return named
			}
		}
	}
	return path + "-meta.xml"
}

// leavesOut reports whether sf does not read a source file: the file is
// ignored, or it is a content file whose -meta.xml file is ignored.  sf
// reads the content file of a static resource or a document when only the
// content file is ignored.
func (f *forceIgnore) leavesOut(path string) bool {
	if isMetaFile(path) {
		return f.ignores(path)
	}
	meta := f.metaFileOf(path)
	if f.ignores(meta) {
		return true
	}
	if !f.ignores(path) {
		return false
	}
	_, parts := f.splitAtTypeDirectory(path)
	if len(parts) < 2 || strings.Count(filepath.Base(path), ".") != 1 {
		return true
	}
	mixed := parts[0] == "documents" || (parts[0] == "staticresources" && len(parts) == 2)
	return !mixed || !isRegularFile(meta)
}

// leavesOutRetrieved reports whether a retrieve does not write a file: the
// file, its -meta.xml file, or the .object-meta.xml file of the custom
// object it belongs to is ignored.
func (f *forceIgnore) leavesOutRetrieved(path string) bool {
	if f.ignores(path) || (!isMetaFile(path) && f.ignores(f.metaFileOf(path))) {
		return true
	}
	parent, parts := f.splitAtTypeDirectory(path)
	return len(parts) == 4 && parts[0] == "objects" &&
		f.ignores(filepath.Join(parent, parts[0], parts[1], parts[1]+".object-meta.xml"))
}

// componentDirectory returns the directory of the bundle or the expanded
// static resource that a file is in, and the paths its -meta.xml file can
// have.  directory is "" when the file is not in one.
func (f *forceIgnore) componentDirectory(path string) (directory string, metaFiles []string) {
	parent, parts := f.splitAtTypeDirectory(path)
	if len(parts) < 3 {
		return "", nil
	}
	directory = filepath.Join(parent, parts[0], parts[1])
	switch parts[0] {
	case "lwc":
		return directory, []string{filepath.Join(directory, parts[1]+".js-meta.xml")}
	case "aura":
		for _, suffix := range auraSuffixes {
			metaFiles = append(metaFiles, filepath.Join(directory, parts[1]+suffix+"-meta.xml"))
		}
		return directory, metaFiles
	case "staticresources":
		return directory, []string{directory + ".resource-meta.xml"}
	}
	return "", nil
}

func ignoredMetaFileError(meta, path string) error {
	return newError("UnexpectedForceIgnore", "Metadata xml file %s is forceignored but is required for %s.", meta, path)
}

// check returns the error sf gives when .forceignore covers a part of a
// component that the rest of the component cannot do without.  files holds
// the absolute paths of the files that are read or written.
func (f *forceIgnore) check(files []string) error {
	listed := make(map[string]bool, len(files))
	for _, file := range files {
		listed[file] = true
	}
	exists := func(path string) bool { return listed[path] || isRegularFile(path) }
	for _, file := range files {
		if f.ignores(file) {
			continue
		}
		directory, metaFiles := f.componentDirectory(file)
		for _, meta := range metaFiles {
			if f.ignores(meta) && exists(meta) {
				return ignoredMetaFileError(meta, directory)
			}
		}
		if !isMetaFile(file) {
			continue
		}
		_, parts := f.splitAtTypeDirectory(file)
		if len(parts) < 2 {
			continue
		}
		content := strings.TrimSuffix(file, "-meta.xml")
		if metadataType, ok := contentFileTypes[filepath.Ext(content)]; ok && directory == "" && f.ignores(content) && exists(content) {
			return &Error{
				Name:     "NoSourceIgnoreError",
				Message:  metadataType + " metadata types require source files, but " + content + " is forceignored.",
				ExitCode: 1,
				Actions: []string{"- Metadata types with content are composed of two files: a content file (ie MyApexClass.cls) and a -meta.xml file (i.e MyApexClass.cls-meta.xml). You must include both files in your .forceignore file. Or try appending “\\*” to your existing .forceignore entry.\n\n" +
					"See <https://developer.salesforce.com/docs/atlas.en-us.sfdx_dev.meta/sfdx_dev/sfdx_dev_exclude_source.htm> for examples"},
			}
		}
		if parts[0] == "staticresources" && len(parts) == 2 {
			expanded := strings.TrimSuffix(content, ".resource")
			if inside, err := regularFiles(expanded); err == nil && len(inside) > 0 && f.ignoresAll(inside) {
				return newError("NoContentFoundError", "SourceComponent %s (metadata type = StaticResource) is missing its content file.", filepath.Base(expanded))
			}
		}
	}
	return nil
}

// checkPath checks the files at path, a source file or directory.
func (f *forceIgnore) checkPath(path string) error {
	files, err := regularFiles(path)
	if err != nil {
		return err
	}
	if len(files) == 1 && files[0] == path && !isMetaFile(path) && !f.ignores(path) {
		if meta := f.metaFileOf(path); f.ignores(meta) && isRegularFile(meta) {
			return ignoredMetaFileError(meta, path)
		}
	}
	return f.check(files)
}

func (f *forceIgnore) ignoresAll(files []string) bool {
	for _, file := range files {
		if !f.ignores(file) {
			return false
		}
	}
	return true
}

// regularFiles lists the files at path, which is a file or a directory.
func regularFiles(path string) ([]string, error) {
	var files []string
	err := filepath.Walk(path, func(walked string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			files = append(files, walked)
		}
		return err
	})
	return files, err
}

// ignoredFiles lists the ignored files under dir, relative to the project
// root.
func (f *forceIgnore) ignoredFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && f.ignores(path) {
			absolute, _ := filepath.Abs(path)
			relative, _ := filepath.Rel(f.root, absolute)
			files = append(files, filepath.ToSlash(relative))
		}
		return nil
	})
	return files, err
}

// mirrorWithoutIgnored copies dir to a temporary directory, leaving out
// ignored files, and returns the copy.  It returns dir itself when nothing
// under it is ignored.
func (f *forceIgnore) mirrorWithoutIgnored(dir string) (mirror string, cleanup func(), err error) {
	cleanup = func() {}
	anyIgnored := false
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() && f.leavesOut(path) {
			anyIgnored = true
		}
		return nil
	})
	if !anyIgnored {
		return dir, cleanup, nil
	}
	mirror, err = os.MkdirTemp("", "sf-forceignore")
	if err != nil {
		return "", cleanup, err
	}
	cleanup = func() { os.RemoveAll(mirror) }
	err = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(mirror, relative)
		if !info.Mode().IsRegular() || f.leavesOut(path) {
			return nil
		}
		// A directory without files that are read is not in the copy.
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	return mirror, cleanup, err
}
