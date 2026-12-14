// Package brand is the single source of the app's name and of the identities
// that users or other programs store. It depends on nothing.
//
// RENAME CHECKLIST. A rename must touch:
//   - the constants in this package;
//   - mygo.json's identifier (BundleID): changing it orphans every existing
//     keychain item, so it needs a vault migration after release;
//   - third_party/go-mitmproxy/cert's CA constants, which this package mirrors
//     because that patched dependency is a separate Go module; its proxy header
//     names if HeaderPrefix changes;
//   - locales/en.json and locales/zh-Hans.json, then regenerate
//     locales/catalog_gen.go; TestLocaleBrandKeys lists every affected key;
//   - packaging: mygo.json's name/main/linux.command, the cmd/ directory names,
//     .github/workflows, scripts and .gitignore;
//   - docs: README.md, docs/*, PRIVACY.md, THIRD_PARTY_NOTICES.md, and
//     skills/vscroxy/SKILL.md;
//   - the update repository and issue URL below.
//
// Frozen, never renamed: the vault, configuration, library, reproduction, MCP-consent
// and list-heading format identifiers ("vscroxy-vault", "vscroxy-config", "vscroxy-library",
// "vscroxy-repro", "vscroxy-mcp-consents", "# vscroxy format N"), the Postman
// response-reference and token-link markers, the session "_vscroxyTiming"
// field, and the pm.vscroxy.* script API. They identify data and scripts that
// outlive a rename; changing them would need a migration, so they stay put.
//
// Existing files keep working after a rename because DataDirName and the CA
// constants only locate or open them, and BundleID only names the keychain
// service. Changing any of them needs a migration: ~/.vscroxy (or .vscroxy in
// a project) for data, the CA files for the installed certificate, and the
// keychain service for the vault key. An existing CA is loaded from disk
// whatever the constants say; changing its name or subject does not revoke it.
package brand

const (
	// Name is the executable, package and MCP identity: vscroxy.
	Name = "vscroxy"
	// DisplayName is the name written for people. It is the same value today
	// and can diverge when a product name differs from the binary name.
	DisplayName = "vscroxy"

	// TitleName is Name with its initial capital, for headers such as
	// X-Vscroxy-*.
	TitleName = "Vscroxy"

	// BundleID is MyGo's app identifier: the macOS bundle ID and the system
	// credential store's service name. Changing it orphans every keychain
	// item; see the package comment.
	BundleID = "dev.vscroxy.app"
	// KeychainService is where the vault key lives. MyGo uses BundleID.
	KeychainService = BundleID

	// DataDirName is the per-user data directory below the home directory and
	// the project directory added to a project folder.
	DataDirName = ".vscroxy"
	// DataDirPath is the data directory shown in UI hints.
	DataDirPath = "~/" + DataDirName
	// KeyLogPath is the TLS key log hint when no data directory is resolved.
	KeyLogPath = DataDirPath + "/keys.log"

	// EnvPrefix prefixes the app's environment variables.
	EnvPrefix = "VSCROXY"
	// HomeEnv selects the data root; --user-data-dir wins over it.
	HomeEnv = EnvPrefix + "_HOME"
	// ControlFileEnv overrides the local automation discovery file.
	ControlFileEnv = EnvPrefix + "_CONTROL_FILE"

	// CLIName and MCPName are the helper executables shipped beside the app.
	CLIName = Name + "-cli"
	MCPName = Name + "-mcp"

	// MCPProgressPrefix prefixes progress tokens sent by the MCP client.
	MCPProgressPrefix = Name + "-"
	// MCPSkillURI and MCPSkillName name the skill resource an MCP client reads.
	MCPSkillURI  = Name + "://skill"
	MCPSkillName = Name + " skill"

	// WindowStateKey is MyGo's key for the main window's saved bounds.
	WindowStateKey = Name

	// LogName and CrashLogName are the files under <data>/logs.
	LogName      = Name + ".log"
	CrashLogName = Name + "-crash.log"

	// HeaderPrefix is the app's private proxy and replay header prefix.
	HeaderPrefix = "X-" + TitleName + "-"

	// UpdateRepository is the GitHub repository the update check reads.
	UpdateRepository = "BABA983/vscroxy"
	// IssueURL is the prefilled new-issue page.
	IssueURL = "https://github.com/" + UpdateRepository + "/issues/new"
	// UpdateUserAgent names the update check to GitHub.
	UpdateUserAgent = Name + "-update-check"

	// CASubject and CAOrganization are the signing CA's subject. They are
	// mirrored from third_party/go-mitmproxy/cert, a separate Go module.
	CASubject      = Name + " CA"
	CAOrganization = Name
	// CAKeyFile holds the CA certificate and private key; CACertPEMFile and
	// CACertDERFile are the public certificate in PEM and DER form.
	CAKeyFile     = Name + "-ca.pem"
	CACertPEMFile = Name + "-ca-cert.pem"
	CACertDERFile = Name + "-ca-cert.cer"
	// CADirName is the CA directory below the home directory.
	CADirName = DataDirName + "/ca"
	// CATrustName is the name used where a certificate is installed under a
	// short alias: Java's keytool alias, the Android backup and the pkexec
	// prompt.
	CATrustName = Name + "-ca"
	// CACertDownload is the public certificate's download name on the device
	// setup page.
	CACertDownload = CATrustName + ".cer"
	// SystemCAFile is the CA file name in the Linux system trust store.
	SystemCAFile = Name + ".crt"
	// ContainerCAPath is where a generated container command mounts and trusts
	// the CA bundle.
	ContainerCAPath = "/" + Name + "/ca.pem"

	// TerminalDirPrefix, ProfilePrefix and the browser prefixes name the
	// temporary directories cleanup claims as this app's.
	TerminalDirPrefix    = Name + "-terminal-"
	ProfilePrefix        = Name + "-"
	ChromeProfilePrefix  = Name + "-chrome-"
	FirefoxProfilePrefix = Name + "-firefox-"

	// TerminalScriptMarker, FirefoxProfileMarker and ContainerScriptMarker
	// identify files written into other programs' temporary profiles.
	TerminalScriptMarker  = "# Generated by " + Name + " for this window only. No system settings change.\n"
	FirefoxProfileMarker  = "// Generated by " + Name + " for a temporary profile. No system settings change.\n"
	ContainerScriptMarker = "#!/bin/sh\n# Generated by " + Name + " for this container only. No system settings change.\n"

	// AndroidCertResource is the network-security-config resource name for the
	// CA the user copies into an Android project.
	AndroidCertResource = Name + "_ca"
)
