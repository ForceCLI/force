package command

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	forceConfig "github.com/ForceCLI/force/config"
	. "github.com/ForceCLI/force/lib"
)

func TestExpandProductsToFeatures_NoFeaturesOrProducts(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{}, map[string]string{})
	if len(result) != 0 {
		t.Errorf("Expected empty slice, got %v", result)
	}
}

func TestExpandProductsToFeatures_SingleFeature(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{PersonAccounts}, map[string]string{})
	if len(result) != 1 {
		t.Errorf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "PersonAccounts" {
		t.Errorf("Expected PersonAccounts, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_B2BCommerce(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{B2BCommerce}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "B2BCommerce" {
		t.Errorf("Expected B2BCommerce, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_MultipleFeatures(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{PersonAccounts, ContactsToMultipleAccounts}, map[string]string{})
	if len(result) != 2 {
		t.Errorf("Expected 2 features, got %d", len(result))
	}
	featureMap := make(map[string]bool)
	for _, f := range result {
		featureMap[f] = true
	}
	if !featureMap["PersonAccounts"] {
		t.Error("Expected PersonAccounts in result")
	}
	if !featureMap["ContactsToMultipleAccounts"] {
		t.Error("Expected ContactsToMultipleAccounts in result")
	}
}

var fscProductFeatures = []string{
	"PersonAccounts",
	"ContactsToMultipleAccounts",
	"FinancialServicesUser:10",
	"FinancialServicesInsuranceUser",
	"InsurancePolicyAdmin:10",
	"InsuranceClaimMgmt:10",
	"InsuranceCalculationUser",
	"FSCAlertFramework",
	"FSCServiceProcess",
	"IndustriesBranchManagement",
	"IndustriesCompliantDataSharing",
	"BusinessRulesEngine",
	"DataProcessingEngine",
	"DecisionTable",
	"DocumentChecklist",
	"IndustriesActionPlan",
	"Assessments",
	"OmniStudioRuntime",
	"OmniStudioDesigner",
	"IndustriesServiceExcellenceAddOn",
	"IndustriesSalesExcellenceAddOn",
}

func TestExpandProductsToFeatures_FSCProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{FSC}, []ScratchFeature{}, map[string]string{})
	if len(result) != len(fscProductFeatures) {
		t.Fatalf("Expected %d features from FSC, got %d: %v", len(fscProductFeatures), len(result), result)
	}
	featureMap := make(map[string]bool)
	for _, f := range result {
		featureMap[f] = true
	}
	for _, want := range fscProductFeatures {
		if !featureMap[want] {
			t.Errorf("Expected %s in FSC", want)
		}
	}
}

func TestExpandProductsToSettings_FSCProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{FSC}, []ScratchSetting{})
	expected := []string{
		"enableS1DesktopEnabled",
		"enableChatter",
		"enableEnhancedNotes",
		"enableIndustriesAssessment",
		"enableInteractionSummaryPref",
		"enableRecordRollup",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d settings from FSC, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, s := range result {
		got[s] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in FSC product settings, missing", want)
		}
	}
}

func TestExpandProductsToFeatures_ProductAndFeature_Deduplication(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{FSC}, []ScratchFeature{PersonAccounts}, map[string]string{})
	if len(result) != len(fscProductFeatures) {
		t.Errorf("Expected %d unique features (FSC includes PersonAccounts), got %d", len(fscProductFeatures), len(result))
	}
}

func TestExpandProductsToFeatures_MultipleProductsAndFeatures(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{FSC}, []ScratchFeature{PersonAccounts, ContactsToMultipleAccounts}, map[string]string{})
	if len(result) != len(fscProductFeatures) {
		t.Errorf("Expected %d unique features, got %d", len(fscProductFeatures), len(result))
	}
}

func TestExpandProductsToFeatures_FeatureWithDefaultQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{FinancialServicesUser}, map[string]string{})
	if len(result) != 1 {
		t.Errorf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "FinancialServicesUser:10" {
		t.Errorf("Expected FinancialServicesUser:10, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_FeatureWithCustomQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{FinancialServicesUser}, map[string]string{"FinancialServicesUser": "5"})
	if len(result) != 1 {
		t.Errorf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "FinancialServicesUser:5" {
		t.Errorf("Expected FinancialServicesUser:5, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_FSCProductWithCustomQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{FSC}, []ScratchFeature{}, map[string]string{"FinancialServicesUser": "20"})
	if len(result) != len(fscProductFeatures) {
		t.Errorf("Expected %d features from FSC, got %d", len(fscProductFeatures), len(result))
	}
	var foundFSU bool
	for _, f := range result {
		if strings.HasPrefix(f, "FinancialServicesUser:") {
			foundFSU = true
			if f != "FinancialServicesUser:20" {
				t.Errorf("Expected FinancialServicesUser:20, got %s", f)
			}
		}
	}
	if !foundFSU {
		t.Error("Expected FinancialServicesUser with custom quantity in result")
	}
}

func TestExpandProductsToFeatures_StateAndCountryPicklist(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{StateAndCountryPicklist}, map[string]string{})
	if len(result) != 1 {
		t.Errorf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "StateAndCountryPicklist" {
		t.Errorf("Expected StateAndCountryPicklist, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_MixedFeaturesIncludingStateAndCountry(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{PersonAccounts, StateAndCountryPicklist, ContactsToMultipleAccounts}, map[string]string{})
	if len(result) != 3 {
		t.Errorf("Expected 3 features, got %d", len(result))
	}
	featureMap := make(map[string]bool)
	for _, f := range result {
		featureMap[f] = true
	}
	if !featureMap["PersonAccounts"] {
		t.Error("Expected PersonAccounts in result")
	}
	if !featureMap["StateAndCountryPicklist"] {
		t.Error("Expected StateAndCountryPicklist in result")
	}
	if !featureMap["ContactsToMultipleAccounts"] {
		t.Error("Expected ContactsToMultipleAccounts in result")
	}
}

func TestExpandProductsToFeatures_Communities(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{Communities}, map[string]string{})
	if len(result) != 1 {
		t.Errorf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "Communities" {
		t.Errorf("Expected Communities, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_CommunitiesProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{CommunitiesProduct}, []ScratchFeature{}, map[string]string{})
	if len(result) != 1 {
		t.Errorf("Expected 1 feature from communities product, got %d", len(result))
	}
	if result[0] != "Communities" {
		t.Errorf("Expected Communities, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_B2BCommerceProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{B2BCommerceProduct}, []ScratchFeature{}, map[string]string{})
	if len(result) != 2 {
		t.Errorf("Expected 2 features from b2bcommerce product, got %d", len(result))
	}
	featureMap := make(map[string]bool)
	for _, f := range result {
		featureMap[f] = true
	}
	if !featureMap["B2BCommerce"] {
		t.Error("Expected B2BCommerce in b2bcommerce product")
	}
	if !featureMap["OrderManagement"] {
		t.Error("Expected OrderManagement in b2bcommerce product")
	}
}

func TestExpandProductsToFeatures_HealthCloudProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{HealthCloudProduct}, []ScratchFeature{}, map[string]string{})
	if len(result) != 2 {
		t.Errorf("Expected 2 features from health cloud product, got %d", len(result))
	}
	featureMap := make(map[string]bool)
	for _, f := range result {
		featureMap[f] = true
	}
	if !featureMap["HealthCloudAddOn"] {
		t.Error("Expected HealthCloudAddOn in health cloud product")
	}
	if !featureMap["HealthCloudUser"] {
		t.Error("Expected HealthCloudUser in health cloud product")
	}
}

func TestExpandProductsToFeatures_ApexUserModeWithPermset(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{ApexUserModeWithPermset}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "ApexUserModeWithPermset" {
		t.Errorf("Expected ApexUserModeWithPermset, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_InvoiceManagement(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{InvoiceManagement}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "InvoiceManagement" {
		t.Errorf("Expected InvoiceManagement, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_EventLogFile(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{EventLogFile}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "EventLogFile" {
		t.Errorf("Expected EventLogFile, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_PlatformCache(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{PlatformCache}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "PlatformCache" {
		t.Errorf("Expected PlatformCache, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_PlatformEncryption(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{PlatformEncryption}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "PlatformEncryption" {
		t.Errorf("Expected PlatformEncryption, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_Knowledge(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{Knowledge}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "Knowledge" {
		t.Errorf("Expected Knowledge, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_DSARPortability(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{DSARPortability}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "DSARPortability" {
		t.Errorf("Expected DSARPortability, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_ProgramManagement(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{ProgramManagement}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "ProgramManagement" {
		t.Errorf("Expected ProgramManagement, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_EmbeddedServiceMessaging(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{EmbeddedServiceMessaging}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "EmbeddedServiceMessaging" {
		t.Errorf("Expected EmbeddedServiceMessaging, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_BYOOTT_DefaultQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{BYOOTT}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "BYOOTT:10" {
		t.Errorf("Expected BYOOTT:10, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_BYOOTT_CustomQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{BYOOTT}, map[string]string{"BYOOTT": "5"})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "BYOOTT:5" {
		t.Errorf("Expected BYOOTT:5, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_EducationCloud_DefaultQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{EducationCloud}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "EducationCloud:10" {
		t.Errorf("Expected EducationCloud:10, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_EducationCloud_CustomQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{EducationCloud}, map[string]string{"EducationCloud": "5"})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "EducationCloud:5" {
		t.Errorf("Expected EducationCloud:5, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_InsuranceAddOns_DefaultQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{InsurancePolicyAdmin, InsuranceClaimMgmt}, map[string]string{})
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	for _, want := range []string{"InsurancePolicyAdmin:10", "InsuranceClaimMgmt:10"} {
		if !got[want] {
			t.Errorf("Expected %s, got %v", want, result)
		}
	}
}

func TestExpandProductsToFeatures_InsurancePolicyAdmin_CustomQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{InsurancePolicyAdmin}, map[string]string{"InsurancePolicyAdmin": "1"})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "InsurancePolicyAdmin:1" {
		t.Errorf("Expected InsurancePolicyAdmin:1, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_ApexIntegrationTests(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{ApexIntegrationTests}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "ApexIntegrationTests" {
		t.Errorf("Expected ApexIntegrationTests, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_LiveMessage(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{LiveMessage}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "LiveMessage" {
		t.Errorf("Expected LiveMessage, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_Enablement(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{Enablement}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "Enablement" {
		t.Errorf("Expected Enablement, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_SurveyAdvancedFeatures(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{SurveyAdvancedFeatures}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "SurveyAdvancedFeatures" {
		t.Errorf("Expected SurveyAdvancedFeatures, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_MessagingProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{MessagingProduct}, []ScratchFeature{}, map[string]string{})
	if len(result) != 3 {
		t.Fatalf("Expected 3 features from messaging product, got %d: %v", len(result), result)
	}
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	for _, want := range []string{"EmbeddedServiceMessaging", "LiveMessage", "BYOOTT:10"} {
		if !got[want] {
			t.Errorf("Expected %s in messaging product, missing", want)
		}
	}
}

func TestExpandProductsToFeatures_EducationCloudProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{EducationCloudProduct}, []ScratchFeature{}, map[string]string{})
	expectedFeatures := []string{
		"EducationCloud:10",
		"AccountingSubledgerGrowthEdition",
		"AccountingSubledgerUser",
		"AdmissionsConnectUser",
		"AdvisorLinkFeature",
		"AdvisorLinkPathwaysFeature",
		"AnalyticsQueryService",
		"Assessments",
		"Communities",
		"ContactsToMultipleAccounts",
		"DataProcessingEngine",
		"DecisionTable",
		"DocGen",
		"DocGenDesigner",
		"DocGenInd",
		"DocumentChecklist",
		"EnableSetPasswordInApi",
		"FlowSites",
		"Fundraising",
		"IndustriesActionPlan",
		"IndustriesSalesExcellenceAddOn",
		"IndustriesServiceExcellenceAddOn",
		"Knowledge",
		"LightningScheduler",
		"LightningServiceConsole",
		"MarketingUser",
		"OmniStudioDesigner",
		"OmniStudioRuntime",
		"PersonAccounts",
		"PublicSectorAccess",
		"SharedActivities",
		"StateAndCountryPicklist",
	}
	if len(result) != len(expectedFeatures) {
		t.Fatalf("Expected %d features from education cloud product, got %d: %v", len(expectedFeatures), len(result), result)
	}
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	for _, want := range expectedFeatures {
		if !got[want] {
			t.Errorf("Expected %s in education cloud product, missing", want)
		}
	}
}

func TestExpandProductsToFeatures_EducationCloudProduct_CustomQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{EducationCloudProduct}, []ScratchFeature{}, map[string]string{"EducationCloud": "20"})
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	if !got["EducationCloud:20"] {
		t.Errorf("Expected EducationCloud:20, got features: %v", result)
	}
}

func TestExpandProductsToSettings_EducationCloudProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{EducationCloudProduct}, []ScratchSetting{})
	expectedSettings := []string{
		"enableRelateContactToMultipleAccounts",
		"enableDisableParallelApexTesting",
		"enableChatter",
		"enableCommunityWorkspaces",
		"networksEnabled",
		"deleteDCIWithFiles",
		"enableEnhancedNotes",
		"enableForecasts",
		"enableS1DesktopEnabled",
		"enableS1EncryptedStoragePref2",
		"enableAcademicOperations",
		"enableAlumniRelations",
		"enableBenefitManagementPreference",
		"enableBenefitAndGoalSharingPref",
		"enableCarePlansPreference",
		"enableDiscoveryFrameworkMetadata",
		"enableEducationCloud",
		"enableFundraising",
		"enableGroupMembershipPref",
		"enableIndustriesAssessment",
		"enableInteractionSummaryPref",
		"enableInteractionSummaryRoleHierarchy",
		"enableStudentSuccess",
		"enableInterestTagging",
		"enableMiddleName",
		"enableNameSuffix",
		"enableOpportunityTeam",
		"enableRevenueSchedule",
		"enableEnhancedPermsetMgmt",
		"enableEnhancedProfileMgmt",
		"enableNewProfileUI",
		"permsetsInFieldCreation",
	}
	if len(result) != len(expectedSettings) {
		t.Fatalf("Expected %d settings from education cloud product, got %d: %v", len(expectedSettings), len(result), result)
	}
	got := make(map[string]bool)
	for _, s := range result {
		got[s] = true
	}
	for _, want := range expectedSettings {
		if !got[want] {
			t.Errorf("Expected %s in education cloud product settings, missing", want)
		}
	}
}

func TestExpandProductsToFeatures_WorkComProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{WorkComProduct}, []ScratchFeature{}, map[string]string{})
	expected := []string{"Communities", "WorkplaceCommandCenterUser", "ForceComPlatform"}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d features from work.com product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in work.com product, missing", want)
		}
	}
}

func TestExpandProductsToSettings_WorkComProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{WorkComProduct}, []ScratchSetting{})
	expected := []string{"enableS1DesktopEnabled", "enableSurvey", "networksEnabled"}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d settings from work.com product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, s := range result {
		got[s] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in work.com product settings, missing", want)
		}
	}
}

func TestExpandProductsToFeatures_NonprofitCloudProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{NonprofitCloudProduct}, []ScratchFeature{}, map[string]string{})
	expected := []string{
		"AccountingSubledgerGrowthEdition",
		"AccountingSubledgerUser",
		"AnalyticsQueryService",
		"Assessments",
		"Communities",
		"ContactsToMultipleAccounts",
		"DataProcessingEngine",
		"DecisionTable",
		"DocGen",
		"DocGenDesigner",
		"DocGenInd",
		"DocumentChecklist",
		"EnableSetPasswordInApi",
		"FinancialServicesUser:10",
		"Fundraising",
		"Grantmaking",
		"IndustriesActionPlan",
		"IndustriesSalesExcellenceAddOn",
		"IndustriesServiceExcellenceAddOn",
		"MarketingUser",
		"NonprofitCloudCaseManagementUser",
		"OmniStudioDesigner",
		"OmniStudioRuntime",
		"OutcomeManagement",
		"PersonAccounts",
		"ProgramManagement",
		"PublicSectorAccess",
		"StateAndCountryPicklist",
		"VolunteerManagement",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d features from nonprofit cloud product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in nonprofit cloud product, missing", want)
		}
	}
}

func TestExpandProductsToSettings_NonprofitCloudProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{NonprofitCloudProduct}, []ScratchSetting{})
	expected := []string{
		"enableS1DesktopEnabled",
		"enableS1EncryptedStoragePref2",
		"enableChatter",
		"enableDisableParallelApexTesting",
		"enableEnhancedNotes",
		"enableBenefitManagementPreference",
		"enableBenefitAndGoalSharingPref",
		"enableCarePlansPreference",
		"enableFundraising",
		"enableGrantmaking",
		"enableGroupMembershipPref",
		"enableOutcomes",
		"enableDisbursementPreference",
		"enableGiftAgreement",
		"enableGiftEntryGrid",
		"enableGiftPlanning",
		"enableInteractionSummaryPref",
		"enableProgramCohorts",
		"enableRecordRollup",
		"enableVolunteerManagement",
		"enableMiddleName",
		"enableNameSuffix",
		"enableInterestTagging",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d settings from nonprofit cloud product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, s := range result {
		got[s] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in nonprofit cloud product settings, missing", want)
		}
	}
}

func TestExpandProductsToFeatures_ManufacturingCloudProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{ManufacturingCloudProduct}, []ScratchFeature{}, map[string]string{})
	expected := []string{
		"Communities",
		"DataProcessingEngine",
		"DecisionTable",
		"EnableSetPasswordInApi",
		"IndustriesActionPlan",
		"IndustriesManufacturingCmty",
		"IndustriesMfgAccountForecast",
		"IndustriesMfgPartnerVisitMgmt",
		"IndustriesMfgProgram",
		"IndustriesMfgRebates",
		"IndustriesMfgTargets",
		"IndustriesSalesExcellenceAddOn",
		"IndustriesServiceExcellenceAddOn",
		"OmniStudioDesigner",
		"OmniStudioRuntime",
		"OrderManagement",
		"PartnerCommunity",
		"ServiceCloud",
		"StateAndCountryPicklist",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d features from manufacturing cloud product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in manufacturing cloud product, missing", want)
		}
	}
}

func TestExpandProductsToSettings_ManufacturingCloudProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{ManufacturingCloudProduct}, []ScratchSetting{})
	expected := []string{
		"enableS1DesktopEnabled",
		"enableChatter",
		"enableDisableParallelApexTesting",
		"enableEnhancedNotes",
		"networksEnabled",
		"enableContextDefinitions",
		"enableIndManufacturing",
		"enableIndustriesMfgAccountForecast",
		"enableIndustriesMfgAdvForecast",
		"enableIndustriesMfgTargets",
		"enableIndustriesMfgProgram",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d settings from manufacturing cloud product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, s := range result {
		got[s] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in manufacturing cloud product settings, missing", want)
		}
	}
}

func TestConvertSettingsToStrings_EnableSurvey(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{EnableSurvey})
	if len(result) != 1 {
		t.Fatalf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableSurvey" {
		t.Errorf("Expected enableSurvey, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_KnowledgeProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{KnowledgeProduct}, []ScratchFeature{}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature from knowledge product, got %d", len(result))
	}
	if result[0] != "Knowledge" {
		t.Errorf("Expected Knowledge, got %s", result[0])
	}
}

func TestExpandProductsToSettings_KnowledgeProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{KnowledgeProduct}, []ScratchSetting{})
	if len(result) != 2 {
		t.Fatalf("Expected 2 settings from knowledge product, got %d", len(result))
	}
	settingMap := make(map[string]bool)
	for _, s := range result {
		settingMap[s] = true
	}
	if !settingMap["enableKnowledge"] {
		t.Error("Expected enableKnowledge in knowledge product")
	}
	if !settingMap["enableLightningKnowledge"] {
		t.Error("Expected enableLightningKnowledge in knowledge product")
	}
}

func TestConvertSettingsToStrings_EnableKnowledge(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{EnableKnowledge})
	if len(result) != 1 {
		t.Fatalf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableKnowledge" {
		t.Errorf("Expected enableKnowledge, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_RevenueCloudProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{RevenueCloudProduct}, []ScratchFeature{}, map[string]string{})
	expected := []string{
		"EnableSetPasswordInApi", "OrderSaveLogicEnabled", "OrderManagement",
		"PartnerCommunity", "Communities", "CustomerCommunityPlus", "CoreCpq",
		"UsageManagement", "BillingAdvanced", "DocGen", "Einstein1AIPlatform",
		"InvoiceManagement",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d features from revenuecloud product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in revenuecloud product, missing", want)
		}
	}
}

func TestExpandProductsToSettings_RevenueCloudProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{RevenueCloudProduct}, []ScratchSetting{})
	expected := []string{
		"enableBillingSetup", "networksEnabled", "enableMultiCurrency",
		"enableExperienceBundleMetadata", "enableS1DesktopEnabled",
		"enableContextDefinitions", "enableEinsteinGptPlatform", "enableOpportunityTeam",
		"enableOrderManagement", "enableOrders", "enableEnhancedCommerceOrders",
		"enableOrderEvents", "enableOptionalPricebook", "enableZeroQuantity",
		"enableNegativeQuantity", "enableQuote", "enableQuotesWithoutOppEnabled",
		"enableHighAvailability", "enablePricingWaterfall",
		"enablePricingWaterfallPersistence", "enableSalesforcePricing",
		"enableRating", "enableRatingWaterfall", "enableRatingWaterfallPersistence",
		"enableCoreCPQ", "enableProductConfigurator", "enableDFOPref",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d settings from revenuecloud product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, s := range result {
		got[s] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in revenuecloud product, missing", want)
		}
	}
}

func TestConvertSettingsToStrings_EnableLightningKnowledge(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{EnableLightningKnowledge})
	if len(result) != 1 {
		t.Fatalf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableLightningKnowledge" {
		t.Errorf("Expected enableLightningKnowledge, got %s", result[0])
	}
}

func TestExpandProductsToSettings_NoProductsOrSettings(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{}, []ScratchSetting{})
	if len(result) != 0 {
		t.Errorf("Expected empty slice, got %v", result)
	}
}

func TestExpandProductsToSettings_SingleSetting(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{}, []ScratchSetting{EnableEnhancedNotes})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableEnhancedNotes" {
		t.Errorf("Expected enableEnhancedNotes, got %s", result[0])
	}
}

func TestExpandProductsToSettings_CommunitiesProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{CommunitiesProduct}, []ScratchSetting{})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting from communities product, got %d", len(result))
	}
	if result[0] != "networksEnabled" {
		t.Errorf("Expected networksEnabled, got %s", result[0])
	}
}

func TestExpandProductsToSettings_B2BCommerceProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{B2BCommerceProduct}, []ScratchSetting{})
	if len(result) != 3 {
		t.Errorf("Expected 3 settings from b2bcommerce product, got %d", len(result))
	}
	settingMap := make(map[string]bool)
	for _, s := range result {
		settingMap[s] = true
	}
	if !settingMap["commerceEnabled"] {
		t.Error("Expected commerceEnabled in b2bcommerce product")
	}
	if !settingMap["enableOrders"] {
		t.Error("Expected enableOrders in b2bcommerce product")
	}
	if !settingMap["enableEnhancedCommerceOrders"] {
		t.Error("Expected enableEnhancedCommerceOrders in b2bcommerce product")
	}
}

func TestExpandProductsToSettings_CommunitiesProductWithAdditionalSetting(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{CommunitiesProduct}, []ScratchSetting{EnableEnhancedNotes})
	if len(result) != 2 {
		t.Errorf("Expected 2 settings, got %d", len(result))
	}
	settingMap := make(map[string]bool)
	for _, s := range result {
		settingMap[s] = true
	}
	if !settingMap["networksEnabled"] {
		t.Error("Expected networksEnabled in result")
	}
	if !settingMap["enableEnhancedNotes"] {
		t.Error("Expected enableEnhancedNotes in result")
	}
}

func TestExpandProductsToSettings_Deduplication(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{CommunitiesProduct}, []ScratchSetting{NetworksEnabled})
	if len(result) != 1 {
		t.Errorf("Expected 1 unique setting (communities includes networksEnabled), got %d", len(result))
	}
	if result[0] != "networksEnabled" {
		t.Errorf("Expected networksEnabled, got %s", result[0])
	}
}

func TestScratchEditionIds_AllEditionsDefined(t *testing.T) {
	expectedEditions := map[ScratchEdition][]string{
		Developer:           {"Developer"},
		Enterprise:          {"Enterprise"},
		Group:               {"Group"},
		Professional:        {"Professional"},
		PartnerDeveloper:    {"Partner Developer", "PartnerDeveloper"},
		PartnerEnterprise:   {"Partner Enterprise", "PartnerEnterprise"},
		PartnerGroup:        {"Partner Group", "PartnerGroup"},
		PartnerProfessional: {"Partner Professional", "PartnerProfessional"},
	}

	if len(ScratchEditionIds) != len(expectedEditions) {
		t.Errorf("Expected %d editions, got %d", len(expectedEditions), len(ScratchEditionIds))
	}

	for edition, expectedIds := range expectedEditions {
		ids, ok := ScratchEditionIds[edition]
		if !ok {
			t.Errorf("Missing edition: %v", edition)
			continue
		}
		if len(ids) != len(expectedIds) {
			t.Errorf("Expected %d IDs for edition %v, got %d", len(expectedIds), edition, len(ids))
			continue
		}
		for i, expected := range expectedIds {
			if ids[i] != expected {
				t.Errorf("Expected ID %q at position %d for edition %v, got %q", expected, i, edition, ids[i])
			}
		}
	}
}

func TestScratchFeatureIds_AllFeaturesDefined(t *testing.T) {
	expectedFeatures := map[string]bool{
		"AnalyticsAdminPerms":                    true,
		"ApexUserModeWithPermset":                true,
		"B2BCommerce":                            true,
		"Communities":                            true,
		"ContactsToMultipleAccounts":             true,
		"DevelopmentWave":                        true,
		"DSARPortability":                        true,
		"EinsteinAnalyticsPlus":                  true,
		"EinsteinBuilderFree":                    true,
		"EventLogFile":                           true,
		"FinancialServicesUser":                  true,
		"HealthCloudAddOn":                       true,
		"HealthCloudUser":                        true,
		"InsightsPlatform":                       true,
		"Knowledge":                              true,
		"LiveAgent":                              true,
		"OrderManagement":                        true,
		"PlatformCache":                          true,
		"PlatformEncryption":                     true,
		"PersonAccounts":                         true,
		"ProgramManagement":                      true,
		"RevSubscriptionManagement":              true,
		"CoreCpq":                                true,
		"ScvMultipartyAndConsult":                true,
		"ServiceCloud":                           true,
		"ServiceCloudVoicePartnerTelephony":      true,
		"StateAndCountryPicklist":                true,
		"WavePlatform":                           true,
		"EnableSetPasswordInApi":                 true,
		"OrderSaveLogicEnabled":                  true,
		"PartnerCommunity":                       true,
		"CustomerCommunity":                      true,
		"CustomerCommunityPlus":                  true,
		"UsageManagement":                        true,
		"BillingAdvanced":                        true,
		"DocGen":                                 true,
		"Einstein1AIPlatform":                    true,
		"EmbeddedServiceMessaging":               true,
		"BYOOTT":                                 true,
		"LiveMessage":                            true,
		"Enablement":                             true,
		"SurveyAdvancedFeatures":                 true,
		"Slack":                                  true,
		"EducationCloud":                         true,
		"AccountingSubledgerGrowthEdition":       true,
		"AccountingSubledgerUser":                true,
		"AdmissionsConnectUser":                  true,
		"AdvisorLinkFeature":                     true,
		"AdvisorLinkPathwaysFeature":             true,
		"AnalyticsQueryService":                  true,
		"Assessments":                            true,
		"DataProcessingEngine":                   true,
		"DecisionTable":                          true,
		"DocGenDesigner":                         true,
		"DocGenInd":                              true,
		"DocumentChecklist":                      true,
		"FlowSites":                              true,
		"Fundraising":                            true,
		"IndustriesActionPlan":                   true,
		"IndustriesSalesExcellenceAddOn":         true,
		"IndustriesServiceExcellenceAddOn":       true,
		"LightningScheduler":                     true,
		"LightningServiceConsole":                true,
		"MarketingUser":                          true,
		"OmniStudioDesigner":                     true,
		"OmniStudioRuntime":                      true,
		"PublicSectorAccess":                     true,
		"SharedActivities":                       true,
		"HighVelocitySales":                      true,
		"InvoiceManagement":                      true,
		"WorkplaceCommandCenterUser":             true,
		"ForceComPlatform":                       true,
		"Division":                               true,
		"Grantmaking":                            true,
		"OutcomeManagement":                      true,
		"NonprofitCloudCaseManagementUser":       true,
		"VolunteerManagement":                    true,
		"FinancialServicesInsuranceUser":         true,
		"FSCAlertFramework":                      true,
		"FSCServiceProcess":                      true,
		"IndustriesBranchManagement":             true,
		"IndustriesCompliantDataSharing":         true,
		"InsuranceCalculationUser":               true,
		"InsuranceClaimMgmt":                     true,
		"InsurancePolicyAdmin":                   true,
		"BusinessRulesEngine":                    true,
		"ApexIntegrationTests":                   true,
		"IndustriesManufacturingCmty":            true,
		"IndustriesMfgAccountForecast":           true,
		"IndustriesMfgAdvncdAccFrcs":             true,
		"IndustriesMfgPartnerVisitMgmt":          true,
		"IndustriesMfgProgram":                   true,
		"IndustriesMfgRebates":                   true,
		"IndustriesMfgTargets":                   true,
		"EnablePRM":                              true,
		"LifeSciencesCloudForCustomerEngagement": true,
		"CleanEnergyProgramManagement":           true,
		"EAndUAgentforce":                        true,
		"EAndUCoreSales":                         true,
		"EAndUCoreSelfServicePortal":             true,
		"EAndUCoreService":                       true,
		"EAndUCoreTimeSheetService":              true,
		"EAndUDataKits":                          true,
		"EAndUDigitalSales":                      true,
		"EAndUSelfServicePortal":                 true,
		"EnergyAndUtilitiesCloud":                true,
	}

	if len(ScratchFeatureIds) != len(expectedFeatures) {
		t.Errorf("Expected %d features, got %d", len(expectedFeatures), len(ScratchFeatureIds))
	}

	for _, ids := range ScratchFeatureIds {
		if len(ids) != 1 {
			t.Errorf("Expected 1 ID per feature, got %d", len(ids))
			continue
		}
		featureName := ids[0]
		if !expectedFeatures[featureName] {
			t.Errorf("Unexpected feature: %s", featureName)
		}
	}
}

func TestConvertSettingsToStrings_NoSettings(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{})
	if len(result) != 0 {
		t.Errorf("Expected empty slice, got %v", result)
	}
}

func TestConvertSettingsToStrings_SingleSetting(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{EnableEnhancedNotes})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableEnhancedNotes" {
		t.Errorf("Expected enableEnhancedNotes, got %s", result[0])
	}
}

func TestConvertSettingsToStrings_EnableQuote(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{EnableQuote})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableQuote" {
		t.Errorf("Expected enableQuote, got %s", result[0])
	}
}

func TestConvertSettingsToStrings_NetworksEnabled(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{NetworksEnabled})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "networksEnabled" {
		t.Errorf("Expected networksEnabled, got %s", result[0])
	}
}

func TestConvertSettingsToStrings_CommerceEnabled(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{CommerceEnabled})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "commerceEnabled" {
		t.Errorf("Expected commerceEnabled, got %s", result[0])
	}
}

func TestConvertSettingsToStrings_EnableApexApprovalLockUnlock(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{EnableApexApprovalLockUnlock})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableApexApprovalLockUnlock" {
		t.Errorf("Expected enableApexApprovalLockUnlock, got %s", result[0])
	}
}

func TestConvertSettingsToStrings_PermsetsInFieldCreation(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{PermsetsInFieldCreation})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "permsetsInFieldCreation" {
		t.Errorf("Expected permsetsInFieldCreation, got %s", result[0])
	}
}

func TestConvertSettingsToStrings_EnableLightningPreviewPref(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{EnableLightningPreviewPref})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableLightningPreviewPref" {
		t.Errorf("Expected enableLightningPreviewPref, got %s", result[0])
	}
}

func TestScratchSettingIds_AllSettingsDefined(t *testing.T) {
	expectedSettings := map[string]bool{
		"enableEnhancedNotes":                   true,
		"enableQuote":                           true,
		"networksEnabled":                       true,
		"commerceEnabled":                       true,
		"enableApexApprovalLockUnlock":          true,
		"permsetsInFieldCreation":               true,
		"enableLightningPreviewPref":            true,
		"enableOrders":                          true,
		"enableEnhancedCommerceOrders":          true,
		"enableLiveAgent":                       true,
		"enableMultiCurrency":                   true,
		"enableCoreCPQ":                         true,
		"enableSubscriptionManagement":          true,
		"enableKnowledge":                       true,
		"enableLightningKnowledge":              true,
		"enableBillingSetup":                    true,
		"enableExperienceBundleMetadata":        true,
		"enableS1DesktopEnabled":                true,
		"enableContextDefinitions":              true,
		"enableEinsteinGptPlatform":             true,
		"enableOpportunityTeam":                 true,
		"enableOrderManagement":                 true,
		"enableOrderEvents":                     true,
		"enableOptionalPricebook":               true,
		"enableZeroQuantity":                    true,
		"enableNegativeQuantity":                true,
		"enableQuotesWithoutOppEnabled":         true,
		"enableHighAvailability":                true,
		"enablePricingWaterfall":                true,
		"enablePricingWaterfallPersistence":     true,
		"enableSalesforcePricing":               true,
		"enableRating":                          true,
		"enableRatingWaterfall":                 true,
		"enableRatingWaterfallPersistence":      true,
		"enableProductConfigurator":             true,
		"enableDFOPref":                         true,
		"enableRelateContactToMultipleAccounts": true,
		"enableDisableParallelApexTesting":      true,
		"enableChatter":                         true,
		"enableCommunityWorkspaces":             true,
		"deleteDCIWithFiles":                    true,
		"enableForecasts":                       true,
		"enableS1EncryptedStoragePref2":         true,
		"enableAcademicOperations":              true,
		"enableAlumniRelations":                 true,
		"enableBenefitManagementPreference":     true,
		"enableBenefitAndGoalSharingPref":       true,
		"enableCarePlansPreference":             true,
		"enableDiscoveryFrameworkMetadata":      true,
		"enableEducationCloud":                  true,
		"enableFundraising":                     true,
		"enableGroupMembershipPref":             true,
		"enableIndustriesAssessment":            true,
		"enableInteractionSummaryPref":          true,
		"enableInteractionSummaryRoleHierarchy": true,
		"enableStudentSuccess":                  true,
		"enableInterestTagging":                 true,
		"enableMiddleName":                      true,
		"enableNameSuffix":                      true,
		"enableRevenueSchedule":                 true,
		"enableEnhancedPermsetMgmt":             true,
		"enableEnhancedProfileMgmt":             true,
		"enableNewProfileUI":                    true,
		"enableSurvey":                          true,

		"enableGrantmaking":                                  true,
		"enableOutcomes":                                     true,
		"enableCompliantDataSharingForBudget":                true,
		"enableCompliantDataSharingForIndividualApplication": true,
		"enableCompliantDataSharingForFundingAward":          true,
		"enableDisbursementPreference":                       true,
		"enableGiftAgreement":                                true,
		"enableGiftEntryGrid":                                true,
		"enableGiftPlanning":                                 true,
		"enableProgramCohorts":                               true,
		"enableRecordRollup":                                 true,
		"enableVolunteerManagement":                          true,
		"enableIndManufacturing":                             true,
		"enableIndustriesMfgAccountForecast":                 true,
		"enableIndustriesMfgAdvForecast":                     true,
		"enableIndustriesMfgTargets":                         true,
		"enableIndustriesMfgProgram":                         true,
		"enablePtnrLeadMgmtMappings":                         true,
		"enableInventoryAllocation":                          true,
		"enableSampleManagement":                             true,
		"enableInventoryReplenishment":                       true,
		"enablePurchaseOrderMgt":                             true,
		"enableWarrantyLCMgmt":                               true,
		"enableMfgServiceConsole":                            true,
		"enableIndustriesFieldService":                       true,
		"enableAutomotiveServiceCampaignManagement":          true,
		"enableLifeSciencesCustomerEngagementBase":           true,
		"enableLifeSciencesActivityPlan":                     true,
		"enableLifeSciencesClinialTrailManagement":           true,
		"enableLifeSciencesConsent":                          true,
		"enableLifeSciencesMergeManagement":                  true,
		"enableLifeSciencesProviderEngagementCompliance":     true,
		"enableLifeSciencesSiteManagement":                   true,
		"enableLifeSciGenericWorkflow":                       true,
		"enableLifeSciInquiry":                               true,
		"enableLifeSciListsAndFilters":                       true,
		"enableAdverseEvents":                                true,
		"enableTrialManagementRandomization":                 true,
		"enableSampleLimits":                                 true,
		"enableVisitInventoryEnabled":                        true,
		"enableVisitPlanningAndExecutionAction":              true,
		"enablePATSTerritoryBasedSharing":                    true,
		"enableBatchManagement":                              true,
		"enableInventoryCount":                               true,
		"enableProductInventoryOperations":                   true,
		"enableTerritoryManagement2":                         true,
		"enableLSC4CEVisits":                                 true,
		"enableActionableList":                               true,
		"enableAppAlerts":                                    true,
		"enableNextBestAction":                               true,
		"enableNextBestCustomer":                             true,
		"enableNextBestMessage":                              true,
		"enableAccountPlan":                                  true,
	}

	if len(ScratchSettingIds) != len(expectedSettings) {
		t.Errorf("Expected %d settings, got %d", len(expectedSettings), len(ScratchSettingIds))
	}

	for _, ids := range ScratchSettingIds {
		if len(ids) != 1 {
			t.Errorf("Expected 1 ID per setting, got %d", len(ids))
			continue
		}
		settingName := ids[0]
		if !expectedSettings[settingName] {
			t.Errorf("Unexpected setting: %s", settingName)
		}
	}
}

func TestScratchCommandHasNamespaceFlag(t *testing.T) {
	flag := scratchCmd.Flags().Lookup("namespace")
	if flag == nil {
		t.Fatal("Flag namespace not found")
	}
}

func TestScratchCommandHasReleaseFlag(t *testing.T) {
	flag := scratchCmd.Flags().Lookup("release")
	if flag == nil {
		t.Fatal("Flag release not found")
	}
}

func TestScratchReleaseIds_AllReleasesDefined(t *testing.T) {
	expectedReleases := map[string]bool{
		"":         true,
		"preview":  true,
		"previous": true,
	}

	if len(ScratchReleaseIds) != len(expectedReleases) {
		t.Errorf("Expected %d releases, got %d", len(expectedReleases), len(ScratchReleaseIds))
	}

	for _, ids := range ScratchReleaseIds {
		if len(ids) != 1 {
			t.Errorf("Expected 1 ID per release, got %d", len(ids))
			continue
		}
		releaseName := ids[0]
		if !expectedReleases[releaseName] {
			t.Errorf("Unexpected release: %s", releaseName)
		}
	}
}

func TestScratchReleaseIds_Preview(t *testing.T) {
	if ScratchReleaseIds[ReleasePreview][0] != "preview" {
		t.Errorf("Expected 'preview' for ReleasePreview, got %s", ScratchReleaseIds[ReleasePreview][0])
	}
}

func TestScratchReleaseIds_Previous(t *testing.T) {
	if ScratchReleaseIds[ReleasePrevious][0] != "previous" {
		t.Errorf("Expected 'previous' for ReleasePrevious, got %s", ScratchReleaseIds[ReleasePrevious][0])
	}
}

func TestScratchReleaseIds_Default(t *testing.T) {
	if ScratchReleaseIds[ReleaseDefault][0] != "" {
		t.Errorf("Expected empty string for ReleaseDefault, got %s", ScratchReleaseIds[ReleaseDefault][0])
	}
}

func TestExpandProductsToFeatures_ServiceCloud(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{ServiceCloud}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "ServiceCloud" {
		t.Errorf("Expected ServiceCloud, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_ScvMultipartyAndConsult_DefaultQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{ScvMultipartyAndConsult}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "ScvMultipartyAndConsult:10" {
		t.Errorf("Expected ScvMultipartyAndConsult:10, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_ScvMultipartyAndConsult_CustomQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{ScvMultipartyAndConsult}, map[string]string{"ScvMultipartyAndConsult": "5"})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "ScvMultipartyAndConsult:5" {
		t.Errorf("Expected ScvMultipartyAndConsult:5, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_ServiceCloudVoicePartnerTelephony_DefaultQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{ServiceCloudVoicePartnerTelephony}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "ServiceCloudVoicePartnerTelephony:10" {
		t.Errorf("Expected ServiceCloudVoicePartnerTelephony:10, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_ServiceCloudVoicePartnerTelephony_CustomQuantity(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{ServiceCloudVoicePartnerTelephony}, map[string]string{"ServiceCloudVoicePartnerTelephony": "25"})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "ServiceCloudVoicePartnerTelephony:25" {
		t.Errorf("Expected ServiceCloudVoicePartnerTelephony:25, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_LiveAgent(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{}, []ScratchFeature{LiveAgent}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature, got %d", len(result))
	}
	if result[0] != "LiveAgent" {
		t.Errorf("Expected LiveAgent, got %s", result[0])
	}
}

func TestExpandProductsToFeatures_LiveAgentProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{LiveAgentProduct}, []ScratchFeature{}, map[string]string{})
	if len(result) != 1 {
		t.Fatalf("Expected 1 feature from liveagent product, got %d", len(result))
	}
	if result[0] != "LiveAgent" {
		t.Errorf("Expected LiveAgent, got %s", result[0])
	}
}

func TestExpandProductsToSettings_LiveAgentProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{LiveAgentProduct}, []ScratchSetting{})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting from liveagent product, got %d", len(result))
	}
	if result[0] != "enableLiveAgent" {
		t.Errorf("Expected enableLiveAgent, got %s", result[0])
	}
}

func TestConvertSettingsToStrings_EnableLiveAgent(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{EnableLiveAgent})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableLiveAgent" {
		t.Errorf("Expected enableLiveAgent, got %s", result[0])
	}
}

func TestConvertSettingsToStrings_EnableMultiCurrency(t *testing.T) {
	result := convertSettingsToStrings([]ScratchSetting{EnableMultiCurrency})
	if len(result) != 1 {
		t.Errorf("Expected 1 setting, got %d", len(result))
	}
	if result[0] != "enableMultiCurrency" {
		t.Errorf("Expected enableMultiCurrency, got %s", result[0])
	}
}

func TestValidateDeviceFlowClientId_RequiresClientId(t *testing.T) {
	if err := validateDeviceFlowClientId(""); err != errDeviceFlowRequiresClientId {
		t.Errorf("Expected errDeviceFlowRequiresClientId, got %v", err)
	}
}

func TestValidateDeviceFlowClientId_AcceptsClientId(t *testing.T) {
	if err := validateDeviceFlowClientId("my-consumer-key"); err != nil {
		t.Errorf("Expected no error with a client id, got %v", err)
	}
}

func TestExpandProductsToFeatures_LifeSciencesProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{LifeSciencesProduct}, []ScratchFeature{}, map[string]string{})
	expected := []string{
		"DocumentChecklist",
		"HealthCloudAddOn",
		"HealthCloudUser",
		"IndustriesActionPlan",
		"IndustriesSalesExcellenceAddOn",
		"LifeSciencesCloudForCustomerEngagement",
		"PersonAccounts",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d features from life sciences product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in life sciences product, missing", want)
		}
	}
}

func TestExpandProductsToSettings_LifeSciencesProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{LifeSciencesProduct}, []ScratchSetting{})
	expected := []string{
		"enableS1DesktopEnabled",
		"enableChatter",
		"enableDisableParallelApexTesting",
		"enableEnhancedNotes",
		"enableContextDefinitions",
		"enableQuote",
		"enableLifeSciencesCustomerEngagementBase",
		"enableLifeSciencesActivityPlan",
		"enableLifeSciencesConsent",
		"enableLifeSciencesMergeManagement",
		"enableLifeSciencesProviderEngagementCompliance",
		"enableLifeSciencesSiteManagement",
		"enableLifeSciGenericWorkflow",
		"enableLifeSciInquiry",
		"enableLifeSciListsAndFilters",
		"enableAdverseEvents",
		"enableSampleLimits",
		"enableVisitInventoryEnabled",
		"enablePATSTerritoryBasedSharing",
		"enableBatchManagement",
		"enableInventoryCount",
		"enableProductInventoryOperations",
		"enableTerritoryManagement2",
		"enableLSC4CEVisits",
		"enableActionableList",
		"enableAppAlerts",
		"enableNextBestAction",
		"enableNextBestCustomer",
		"enableNextBestMessage",
		"enableAccountPlan",
		"enableIndustriesAssessment",
		"enableSurvey",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d settings from life sciences product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, s := range result {
		got[s] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in life sciences product settings, missing", want)
		}
	}
}

func TestSaveNewLoginApiVersion(t *testing.T) {
	cases := []struct {
		name         string
		versions     string
		requested    string
		wantVersion  string
		wantVersions bool
	}{
		{
			name:         "uses_highest_version_above_the_default",
			versions:     `[{"version":"68.0"},{"version":"70.0"},{"version":"69.0"}]`,
			wantVersion:  "70.0",
			wantVersions: true,
		},
		{
			name:         "uses_highest_version_below_the_default",
			versions:     `[{"version":"66.0"},{"version":"67.0"}]`,
			wantVersion:  "67.0",
			wantVersions: true,
		},
		{
			name:         "keeps_the_default_when_the_org_lists_no_versions",
			versions:     `[]`,
			wantVersion:  DefaultApiVersionNumber,
			wantVersions: true,
		},
		{
			name:         "keeps_the_default_when_the_version_list_is_invalid",
			versions:     `not json`,
			wantVersion:  DefaultApiVersionNumber,
			wantVersions: true,
		},
		{
			name:        "keeps_a_requested_version_without_listing_versions",
			versions:    `[{"version":"70.0"}]`,
			requested:   "60.0",
			wantVersion: "60.0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			origConfig := forceConfig.Config
			if err := forceConfig.UseConfigDirectory(t.TempDir()); err != nil {
				t.Fatalf("failed to set config directory: %v", err)
			}
			origVersion := ApiVersionNumber()
			t.Cleanup(func() {
				forceConfig.Config = origConfig
				if err := SetApiVersion(origVersion); err != nil {
					t.Error(err)
				}
			})

			startVersion := DefaultApiVersionNumber
			if tc.requested != "" {
				startVersion = tc.requested
			}
			if err := SetApiVersion(startVersion); err != nil {
				t.Fatal(err)
			}

			listedVersions := false
			mux := http.NewServeMux()
			mux.HandleFunc("/services/data", func(w http.ResponseWriter, r *http.Request) {
				listedVersions = true
				w.Write([]byte(tc.versions))
			})
			mux.HandleFunc("/services/oauth2/userinfo", func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"preferred_username":"user@example.com","organization_id":"00D","user_id":"005"}`))
			})
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"done":true,"totalSize":0,"records":[]}`))
			})
			server := httptest.NewServer(mux)
			defer server.Close()

			session := ForceSession{
				AccessToken: "token",
				InstanceUrl: server.URL,
				EndpointUrl: server.URL,
			}
			if err := saveNewLogin(session, tc.requested != ""); err != nil {
				t.Fatalf("saveNewLogin returned error: %v", err)
			}

			if listedVersions != tc.wantVersions {
				t.Errorf("listed versions = %v, want %v", listedVersions, tc.wantVersions)
			}
			if ApiVersionNumber() != tc.wantVersion {
				t.Errorf("ApiVersionNumber() = %s, want %s", ApiVersionNumber(), tc.wantVersion)
			}
			saved, err := GetAccountCredentials("user@example.com")
			if err != nil {
				t.Fatalf("failed to load saved session: %v", err)
			}
			if saved.SessionOptions.ApiVersion != tc.wantVersion {
				t.Errorf("saved ApiVersion = %s, want %s", saved.SessionOptions.ApiVersion, tc.wantVersion)
			}
			active, err := ActiveLogin()
			if err != nil {
				t.Fatalf("failed to load active login: %v", err)
			}
			if active != "user@example.com" {
				t.Errorf("active login = %s, want user@example.com", active)
			}
		})
	}
}

func TestExpandProductsToFeatures_EnergyUtilitiesProduct(t *testing.T) {
	result := expandProductsToFeatures([]ScratchProduct{EnergyUtilitiesProduct}, []ScratchFeature{}, map[string]string{})
	expected := []string{
		"BusinessRulesEngine",
		"CleanEnergyProgramManagement",
		"Communities",
		"EAndUCoreSales",
		"EAndUCoreService",
		"EAndUCoreTimeSheetService",
		"EAndUDigitalSales",
		"EAndUSelfServicePortal",
		"EnableSetPasswordInApi",
		"EnergyAndUtilitiesCloud",
		"IndustriesActionPlan",
		"OmniStudioDesigner",
		"OmniStudioRuntime",
		"PersonAccounts",
		"ProgramManagement",
		"ServiceCloud",
		"StateAndCountryPicklist",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d features from energy and utilities product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, f := range result {
		got[f] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in energy and utilities product, missing", want)
		}
	}
}

func TestExpandProductsToSettings_EnergyUtilitiesProduct(t *testing.T) {
	result := expandProductsToSettings([]ScratchProduct{EnergyUtilitiesProduct}, []ScratchSetting{})
	expected := []string{
		"enableS1DesktopEnabled",
		"enableS1EncryptedStoragePref2",
		"enableChatter",
		"enableDisableParallelApexTesting",
		"enableEnhancedNotes",
		"networksEnabled",
		"enableContextDefinitions",
		"enableQuote",
		"enableOrders",
		"enableBenefitManagementPreference",
		"enableBenefitAndGoalSharingPref",
		"enableCarePlansPreference",
	}
	if len(result) != len(expected) {
		t.Fatalf("Expected %d settings from energy and utilities product, got %d: %v", len(expected), len(result), result)
	}
	got := make(map[string]bool)
	for _, s := range result {
		got[s] = true
	}
	for _, want := range expected {
		if !got[want] {
			t.Errorf("Expected %s in energy and utilities product, missing", want)
		}
	}
}
