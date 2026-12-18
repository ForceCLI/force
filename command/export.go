package command

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ForceCLI/force/config"
	. "github.com/ForceCLI/force/error"
	. "github.com/ForceCLI/force/lib"
	"github.com/spf13/cobra"
)

func init() {
	exportCmd.Flags().BoolP("warnings", "w", false, "display warnings about metadata that cannot be retrieved")
	exportCmd.Flags().StringSliceP("exclude", "x", []string{}, "exclude metadata type")

	RootCmd.AddCommand(exportCmd)
}

var exportCmd = &cobra.Command{
	Use:   "export [dir]",
	Short: "Export metadata to a local directory",
	Example: `
  force export
  force export [directory]
  force export -x ApexClass -x CustomObject
`,
	Args: cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		var root string
		var err error
		if len(args) == 1 {
			root, err = filepath.Abs(args[0])
			if err != nil {
				fmt.Printf("Error obtaining file path\n")
				ErrorAndExit(err.Error())
			}
		} else {
			root, err = config.GetSourceDir()
			if err != nil {
				fmt.Printf("Error obtaining root directory\n")
				ErrorAndExit(err.Error())
			}
		}
		excludeMetadataNames, _ := cmd.Flags().GetStringSlice("exclude")
		showWarnings, _ := cmd.Flags().GetBool("warnings")
		runExport(root, excludeMetadataNames, showWarnings)
	},
}

func runExport(root string, excludeMetadataNames []string, showWarnings bool) {
	sobjects, err := force.ListSobjects()
	if err != nil {
		ErrorAndExit(err.Error())
	}
	query := make(ForceMetadataQuery, 0)
	customObject := "CustomObject"

	sort.Strings(excludeMetadataNames)

	if !isExcluded(excludeMetadataNames, customObject) {
		stdObjects := make([]string, 1, len(sobjects)+1)
		stdObjects[0] = "*"
		for _, sobject := range sobjects {
			name := sobject["name"].(string)
			if !sobject["custom"].(bool) && !strings.HasSuffix(name, "__Tag") && !strings.HasSuffix(name, "__History") && !strings.HasSuffix(name, "__Share") {
				stdObjects = append(stdObjects, name)
			}
		}
		stdObjects = append(stdObjects, "Activity")

		query = append(query, ForceMetadataQueryElement{Name: []string{customObject}, Members: stdObjects})
	}

	metadataNames := []string{"AccountSettings",
		"ActivitiesSettings",
		"AddressSettings",
		"AnalyticSnapshot",
		"ApexClass",
		"ApexComponent",
		"ApexEmailNotifications",
		"ApexPage",
		"ApexTrigger",
		"ApprovalProcess",
		"AssignmentRules",
		"Audience",
		"AuraDefinitionBundle",
		"AuthProvider",
		"AutoResponseRules",
		"BrandingSet",
		"BusinessHoursSettings",
		"BusinessProcess",
		"CallCenter",
		"CaseSettings",
		"ChatterAnswersSettings",
		"CleanDataService",
		"CompanySettings",
		"Community",
		"CompactLayout",
		"ConnectedApp",
		"ContentAsset",
		"ContractSettings",
		"CorsWhitelistOrigin",
		"CustomApplication",
		"CustomApplicationComponent",
		"CustomField",
		"CustomHelpMenuSection",
		"CustomLabels",
		"CustomMetadata",
		"CustomNotificationType",
		"CustomObjectTranslation",
		"CustomPageWebLink",
		"CustomPermission",
		"CustomSite",
		"CustomTab",
		"DataCategoryGroup",
		"DataWeaveResource",
		"DuplicateRule",
		"EntitlementProcess",
		"EntitlementSettings",
		"EntitlementTemplate",
		"ExperienceBundle",
		"ExternalCredential",
		"ExternalClientApplication",
		"ExtlClntAppConfigurablePolicies",
		"ExtlClntAppGlobalOauthSettings",
		"ExtlClntAppOauthConfigurablePolicies",
		"ExtlClntAppOauthSettings",
		"ExternalDataSource",
		"ExternalServiceRegistration",
		"FieldSet",
		"FlexiPage",
		"Flow",
		"FlowTest",
		"FlowDefinition",
		"Folder",
		"ForecastingSettings",
		"FundraisingConfig",
		"GlobalValueSet",
		"Group",
		"HomePageComponent",
		"HomePageLayout",
		"IdeasSettings",
		"KnowledgeSettings",
		"Layout",
		"Letterhead",
		"LightningComponentBundle",
		"LightningMessageChannel",
		"LightningOutApp",
		"ListView",
		"LiveAgentSettings",
		"LiveChatAgentConfig",
		"LiveChatButton",
		"LiveChatDeployment",
		"MatchingRules",
		"MilestoneType",
		"MobileSettings",
		"NamedCredential",
		"NamedFilter",
		"NavigationMenu",
		"Network",
		"NotificationTypeConfig",
		"OmniDataTransform",
		"OmniIntegrationProcedure",
		"OmniScript",
		"OmniUiCard",
		"OpportunitySettings",
		"PermissionSet",
		"PermissionSetGroup",
		"PlatformEventChannel",
		"PlatformEventChannelMember",
		"PlatformEventSubscriberConfig",
		"Portal",
		"PostTemplate",
		"ProductSettings",
		"Profile",
		"ProfileSessionSetting",
		"Queue",
		"QuickAction",
		"QuoteSettings",
		"RecordAggregationDefinition",
		"RecordType",
		"RestrictionRule",
		"RemoteSiteSetting",
		"ReportType",
		"Role",
		"SamlSsoConfig",
		"Scontrol",
		"SecuritySettings",
		"SharingReason",
		"SharingRules",
		"Skill",
		"SlackApp",
		"StaticResource",
		"Territory",
		"Territory2Type",
		"Translations",
		"UiFormatSpecificationSet",
		"ValidationRule",
		"ViewDefinition",
		"Workflow",
	}

	for _, name := range metadataNames {
		if !isExcluded(excludeMetadataNames, name) {
			query = append(query, ForceMetadataQueryElement{Name: []string{name}, Members: []string{"*"}})
		}
	}

	folders, err := force.GetAllFolders()
	if err != nil {
		err = fmt.Errorf("Could not get folders: %s", err.Error())
		ErrorAndExit(err.Error())
	}
	for foldersType, foldersName := range folders {
		if foldersType == "Email" {
			foldersType = "EmailTemplate"
		}
		members, err := force.GetMetadataInFolders(foldersType, foldersName)
		if err != nil {
			err = fmt.Errorf("Could not get metadata in folders: %s", err.Error())
			ErrorAndExit(err.Error())
		}

		if !isExcluded(excludeMetadataNames, string(foldersType)) {
			query = append(query, ForceMetadataQueryElement{Name: []string{string(foldersType)}, Members: members})
		}
	}

	if err := os.MkdirAll(root, 0755); err != nil {
		ErrorAndExit(err.Error())
	}
	problems, err := force.Metadata.RetrieveToDir(root, query)
	if err != nil {
		fmt.Printf("Encountered and error with retrieve...\n")
		ErrorAndExit(err.Error())
	}
	if showWarnings {
		for _, problem := range problems {
			fmt.Fprintln(os.Stderr, problem)
		}
	}
	fmt.Printf("Exported to %s\n", root)
}

func isExcluded(excludeMetadataNames []string, name string) bool {
	index := sort.SearchStrings(excludeMetadataNames, name)

	return index < len(excludeMetadataNames) && excludeMetadataNames[index] == name
}
