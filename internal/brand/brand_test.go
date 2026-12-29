package brand_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/brand"
	mitmcert "github.com/lqqyt2423/go-mitmproxy/cert"
	mitmproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

const repoRoot = "../.."

func TestBundleIDMatchesManifest(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot, "mygo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Identifier string `json:"identifier"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Identifier != brand.BundleID {
		t.Fatalf("mygo.json identifier = %q, brand.BundleID = %q; changing BundleID orphans every existing keychain item", manifest.Identifier, brand.BundleID)
	}
}

// TestThirdPartyCA keeps the constants mirrored in the separate go-mitmproxy
// module in step with this package. Existing CAs load from disk, so a mismatch
// does not revoke them; it only makes the next rename incomplete.
func TestThirdPartyCA(t *testing.T) {
	checks := []struct {
		name string
		got  string
		want string
	}{
		{"CA common name", mitmcert.RootCAName, brand.CASubject},
		{"CA organization", mitmcert.RootCAOrg, brand.CAOrganization},
		{"CA key file", mitmcert.RootCAFile, brand.CAKeyFile},
		{"CA PEM file", mitmcert.RootCACertFile, brand.CACertPEMFile},
		{"CA DER file", mitmcert.RootCACerFile, brand.CACertDERFile},
		{"CA directory", mitmcert.DefaultStoreDir, brand.CADirName},
		{"proxy verify header", mitmproxy.HeaderVerifyUpstream, brand.HeaderPrefix + "Verify-TLS"},
		{"proxy TLS versions header", mitmproxy.HeaderTLSVersions, brand.HeaderPrefix + "TLS-Versions"},
		{"proxy TLS cipher suites header", mitmproxy.HeaderTLSCipherSuites, brand.HeaderPrefix + "TLS-Cipher-Suites"},
		{"proxy strict HTTP header", mitmproxy.HeaderStrictHTTP, brand.HeaderPrefix + "Strict-HTTP"},
		{"proxy error header", mitmproxy.HeaderProxyError, brand.HeaderPrefix + "Proxy-Error"},
		{"proxy error prefix", mitmproxy.ErrorPrefix, brand.ErrorPrefix},
	}
	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("%s = %q, want %q", check.name, check.got, check.want)
		}
	}
}

// TestLocaleBrandKeys is the locale rename checklist. A new name use in either
// catalog fails here until it is added deliberately; a rename updates this list,
// the two JSON files and the generated catalog.
func TestLocaleBrandKeys(t *testing.T) {
	want := []string{
		"aboutLicenseLine",
		"aboutVscroxy",
		"agentSkillModified",
		"allowAgentsToControl",
		"binaryContentEditOutside",
		"blockedLinkTitle",
		"cliExecutableMissing",
		"cliInstallAdminMessage",
		"cliInstalledFallback",
		"cliNotInAppBundle",
		"cliUninstallAdminMessage",
		"cliUninstalledAt",
		"clientTrustStep",
		"commandLineToolHint",
		"containerCaMounted",
		"containerProxyHint",
		"cookiesPersistentSaved",
		"dataFolderHint",
		"deviceAlreadyPointsAtVscroxy",
		"externalLinkConfirmationTitle",
		"factoryResetDone",
		"factoryResetMessage",
		"factoryResetTitle",
		"howVscroxyLooks",
		"installCliInPath",
		"installingUpdate",
		"keepAwakeReason",
		"largerThan8Mib",
		"localAutomationAbout",
		"mcpExecutableMissing",
		"n2DownloadTheCertificateUrl",
		"nodeExtraCaCertsAdds",
		"notSession",
		"openVscroxyAtLogin",
		"openVscroxyAtLoginHint",
		"openVscroxyAtLoginOff",
		"openVscroxyAtLoginOn",
		"projectFolderHint",
		"quitUnexpectedly",
		"reproCollectionDescription",
		"saveConflictDetail",
		"savingCreatesMock",
		"sendTrafficFromOtherDevices",
		"serverCertificatesHint",
		"signingCaAfterSave",
		"signingCaGenerated",
		"sslCABundleNote",
		"startedContainerThroughVscroxy",
		"theFirstSendGetsThe",
		"thePartsYouChooseReplace",
		"theSnippetTrustsTheCaOnlyIn",
		"trayQuit",
		"trayShow",
		"updateAvailable",
		"updateAvailableHint",
		"updateRunsAtNextLaunch",
		"usesAdbReverseSo127",
		"whatsNew",
		"whereVscroxyListensAndWhere",
	}

	got := map[string]bool{}
	for _, locale := range []string{"en", "zh-Hans"} {
		path := filepath.Join(repoRoot, "locales", locale+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var messages map[string]any
		if err := json.Unmarshal(data, &messages); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for key, value := range messages {
			if messageMentions(value) {
				got[key] = true
			}
		}
	}
	keys := make([]string, 0, len(got))
	for key := range got {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, want) {
		t.Fatalf("locale keys mentioning %q changed:\n got: %v\nwant: %v\nupdate the JSON files and regenerate locales/catalog_gen.go", brand.Name, keys, want)
	}
}

// messageMentions reports whether a locale value, including a nested plural
// map, contains the app name.
func messageMentions(value any) bool {
	switch value := value.(type) {
	case string:
		return strings.Contains(strings.ToLower(value), strings.ToLower(brand.Name))
	case map[string]any:
		for _, child := range value {
			if messageMentions(child) {
				return true
			}
		}
	case []any:
		if slices.ContainsFunc(value, messageMentions) {
			return true
		}
	}
	return false
}
