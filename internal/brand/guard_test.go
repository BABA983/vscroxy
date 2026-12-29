package brand_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// allowance marks a literal that must keep the old name for a reason. A
// prefix also covers generated strings that begin with a frozen marker.
type allowance struct {
	prefix string
	reason string
}

// allowedNameUses is the complete, justified list of name literals outside
// internal/brand. Everything else must use a brand constant, so a rename does
// not leave a stale literal behind.
var allowedNameUses = map[string][]allowance{
	"internal/vault/vault.go": {
		{"vscroxy-vault", "frozen vault format ID and AAD; changing it makes existing vaults unreadable"},
	},
	"internal/app/config_bundle.go": {
		{"vscroxy-config", "frozen configuration export format ID"},
	},
	"internal/app/library_transfer.go": {
		{"vscroxy-library", "frozen request library backup format ID"},
	},
	"internal/repro/repro.go": {
		{"vscroxy-repro", "frozen reproduction bundle format ID"},
	},
	"internal/app/mcp_consent.go": {
		{"vscroxy-mcp-consents", "frozen MCP consent format ID"},
	},
	"internal/store/formats.go": {
		{"{\"format\":\"vscroxy-mcp-consents\"", "frozen MCP consent migration fixture"},
	},
	"internal/store/version.go": {
		{"# vscroxy format ", "frozen line-list format header"},
	},
	"internal/postman/response_ref.go": {
		{"vscroxy response reference:", "frozen Postman response-reference marker"},
	},
	"internal/app/token_links_apply.go": {
		{"// vscroxy token link:", "frozen token-link marker written into user collections"},
	},
	"internal/app/session.go": {
		{"json:\"_vscroxyTiming", "frozen session field, owned by another thread"},
		{"vscroxy.har", "default HAR export name, owned by another thread"},
		{"vscroxy", "HAR creator name, owned by another thread"},
	},
	"internal/capture/capture.go": {
		{"vscroxy-bodies-", "temporary body directory prefix, owned by another thread"},
		{"vscroxy:", "proxy error body prefix, owned by another thread"},
		{"blocked by vscroxy", "blocked response text, owned by another thread"},
	},
	"third_party/go-mitmproxy/cert/self_sign_ca.go": {
		{"vscroxy-ca.pem", "patched dependency's CA key file; mirrored by TestThirdPartyCA"},
		{"vscroxy-ca-cert.pem", "patched dependency's CA PEM file; mirrored by TestThirdPartyCA"},
		{"vscroxy-ca-cert.cer", "patched dependency's CA DER file; mirrored by TestThirdPartyCA"},
		{"vscroxy CA", "patched dependency's CA common name; mirrored by TestThirdPartyCA"},
		{"vscroxy", "patched dependency's CA organization"},
		{".vscroxy/ca", "patched dependency's default CA directory; mirrored by TestThirdPartyCA"},
	},
	"third_party/go-mitmproxy/cert/permissions_other.go": {
		{".vscroxy-ca-", "patched dependency's temporary CA prefix"},
	},
	"third_party/go-mitmproxy/cert/permissions_windows.go": {
		{".vscroxy-ca-", "patched dependency's temporary CA prefix"},
	},
	"third_party/go-mitmproxy/proxy/proxy.go": {
		{"X-Vscroxy-", "patched dependency's private proxy headers; mirrored by TestThirdPartyCA"},
	},
	"third_party/go-mitmproxy/proxy/attacker.go": {
		{"vscroxy:", "patched dependency's proxy error body"},
	},
	"third_party/go-mitmproxy/proxy/entry.go": {
		{"vscroxy:", "patched dependency's SOCKS error body"},
	},
	"skills/skills.go": {
		{"vscroxy/SKILL.md", "go:embed path cannot be an expression"},
	},
}

// skipDirs exempts real packages the guard must not inspect. The walk also
// skips the directories the go tool ignores: dot-prefixed, underscore-prefixed
// and testdata directories.
var skipDirs = map[string]bool{
	"internal/brand":   true,
	"internal/gallery": true,
	"locales":          true,
}

var skipFiles = map[string]bool{
	"internal/app/gallery.go": true, // gallery fixtures are fake demo data
}

// TestNoStrayBrandLiterals is the rename guard: a non-test Go file outside the
// brand package (and the gallery fixtures, locale catalogs and module path)
// may not gain a new vscroxy/baba983 string literal. Add a justified allowance
// only for a value that must stay frozen.
func TestNoStrayBrandLiterals(t *testing.T) {
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	var failures []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			name := entry.Name()
			if skipDirs[rel] || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || skipFiles[rel] {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			if !mentionsBrand(value) || strings.HasPrefix(value, "github.com/baba983/vscroxy") {
				return true
			}
			for _, allow := range allowedNameUses[rel] {
				if strings.HasPrefix(value, allow.prefix) {
					return true
				}
			}
			pos := fset.Position(lit.Pos())
			failures = append(failures, pos.String()+": "+lit.Value)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(failures) > 0 {
		t.Fatalf("new vscroxy name literals; use internal/brand instead (or add a justified frozen allowance):\n%s", strings.Join(failures, "\n"))
	}
}

func mentionsBrand(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(lower, "vscroxy") || strings.Contains(lower, "baba983")
}
