package command

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCheckPathsExist(t *testing.T) {
	chdir(t, t.TempDir())
	writeTestFile(t, filepath.Join("layouts", "Inquiry Layout.layout-meta.xml"), "<Layout/>")
	writeTestFile(t, filepath.Join("classes", "One.cls"), "class One {}")
	const quotedPath = `"layouts/Inquiry Layout.layout-meta.xml"`
	const quoteAdvice = "The quotes are part of the path."

	tests := []struct {
		name  string
		paths []string
		want  []string
		avoid []string
	}{
		{"files and directories that exist", []string{"classes/One.cls", "layouts/Inquiry Layout.layout-meta.xml", "classes"}, nil, nil},
		{"missing paths", []string{"classes/One.cls", "classes/Two.cls", "classes/Three.cls"},
			[]string{"classes/Two.cls: no such file or directory", "classes/Three.cls: no such file or directory"},
			[]string{"One.cls", quoteAdvice}},
		{"a path that git quoted", []string{"classes/One.cls", quotedPath},
			[]string{quotedPath + ": no such file or directory", quoteAdvice}, []string{"One.cls"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkPathsExist(tt.paths)
			if len(tt.want) == 0 {
				if err != nil {
					t.Errorf("error = %v, want none", err)
				}
				return
			}
			if err == nil {
				t.Fatal("no error for a missing path")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error lacks %q:\n%s", want, err)
				}
			}
			for _, avoid := range tt.avoid {
				if strings.Contains(err.Error(), avoid) {
					t.Errorf("error has %q:\n%s", avoid, err)
				}
			}
		})
	}
}

func TestCheckPathsExistLimitsTheListedPaths(t *testing.T) {
	chdir(t, t.TempDir())
	var paths []string
	for i := 0; i < maxMissingPaths+3; i++ {
		paths = append(paths, "missing"+strconv.Itoa(i)+".cls")
	}
	err := checkPathsExist(paths)
	if err == nil || strings.Count(err.Error(), "no such file") != maxMissingPaths || !strings.HasSuffix(err.Error(), "and 3 more") {
		t.Errorf("error = %v", err)
	}
}

func TestDeletedBundleFileIsPushedAsItsBundle(t *testing.T) {
	chdir(t, t.TempDir())
	writeTestFile(t, filepath.Join("src", "lwc", "card", "card.js"), "")
	path := replaceComponentWithBundle(filepath.Join("src", "lwc", "card", "deleted.html"))
	if err := checkPathsExist([]string{path}); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}
