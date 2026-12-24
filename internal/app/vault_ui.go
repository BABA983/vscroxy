package app

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/vault"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// vaultKeyName is the vault key's entry in the system's credential store.
const vaultKeyName = "vault-key"

// credentials is where the vault key lives: the system's credential store,
// replaced in tests so they never touch the user's keychain.
var credentials interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte, options ...mygo.SecretOptions) error
} = mygo.Secrets

// vaultState is the vault, opened on first use: reading the key may ask the
// user to unlock their keychain, so starting the app never does.
type vaultState struct {
	path, keyPath string
	loaded        bool
	key           []byte
	secrets       vault.Secrets
	// keyInFile says the key is in keyPath: this system has no credential
	// store, so the file's permissions are its only protection.
	keyInFile bool
	problem   string

	// scripts lets request scripts use pm.vault; scriptsDraft is the
	// dialog's unsaved choice.
	scripts, scriptsDraft bool

	open        bool
	rows        []vaultRow
	editProblem string
	resetting   bool
}

type vaultRow struct {
	name, value, domains string
	revealed             bool
}

// ensureVault opens the vault, making a new key and an empty vault when
// there is neither. A vault file whose key is gone is reported, never
// replaced, so its secrets are not silently lost.
func (a *app) ensureVault() error {
	v := &a.vault
	if v.loaded {
		return nil
	}
	data, err := a.file(v.path).Read()
	exists := data != nil
	if err != nil {
		return a.vaultFailed(err)
	}
	key, inFile, err := a.vaultKey(!exists)
	if err != nil {
		return a.vaultFailed(err)
	}
	var secrets vault.Secrets
	if exists {
		if secrets, err = vault.Open(key, data); err != nil {
			return a.vaultFailed(err)
		}
	}
	v.loaded, v.key, v.keyInFile, v.secrets, v.problem = true, key, inFile, secrets, ""
	return nil
}

func (a *app) vaultFailed(err error) error {
	a.vault.problem = err.Error()
	return err
}

// vaultKey reads the key from the credential store, or the key file when the
// system has none; create makes and keeps a new one when neither holds it.
func (a *app) vaultKey(create bool) (key []byte, inFile bool, err error) {
	v := &a.vault
	key, err = credentials.Get(vaultKeyName)
	unsupported := errors.Is(err, errors.ErrUnsupported)
	switch {
	case err == nil:
		return key, false, nil
	case !errors.Is(err, mygo.ErrSecretNotFound) && !unsupported:
		return nil, false, fmt.Errorf("%s: %w", locales.ProblemVaultRead(), err)
	}
	if key, err := os.ReadFile(v.keyPath); err == nil {
		return key, true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}
	if !create {
		return nil, false, errors.New(locales.ProblemVaultMissing())
	}
	key = vault.NewKey()
	if err := credentials.Set(vaultKeyName, key); err == nil {
		return key, false, nil
	} else if !errors.Is(err, errors.ErrUnsupported) {
		return nil, false, fmt.Errorf("%s: %w", locales.ProblemVaultKeep(), err)
	}
	if err := os.MkdirAll(filepath.Dir(v.keyPath), 0o700); err != nil {
		return nil, false, err
	}
	return key, true, store.WriteFile(v.keyPath, key)
}

// sendContext is inheritance plus the vault, opened when the request, or
// the auth it inherits, reads a {{vault:name}}. Lookups use a snapshot, so a
// send in flight is unaffected by later edits.
func (a *app) sendContext(r request.Request) request.Context {
	in := a.requestContext(r, a.runResolver())
	in.Environment = a.activeEnv
	in.EnvironmentInitial = maps.Clone(a.activeEnvironment().Vars)
	return in
}

// Only the resolver is shared across a run. Each request can inherit different
// auth and may need to unlock the vault or token store for the first time.
func (a *app) requestContext(r request.Request, resolve request.Resolver) request.Context {
	in := a.executionContext(r.Collection, resolve)
	in.ScriptVault, in.Tokens = a.vault.scripts, &a.tokens
	in.Certificates = a.certificates.Clone()
	r.Auth, _ = in.InheritAuth(r.Auth)
	if r.Auth.Type == request.AuthOAuth2 {
		// Tokens from a previous run are sealed; opening them needs the vault
		// key, so it happens on the first OAuth send rather than at startup.
		_ = a.ensureOAuthTokens()
	}
	names := r.Variables()
	if r.Auth.Type == request.AuthOAuth2 {
		names = append(names, r.Auth.OAuth2.Variables()...)
	}
	reads := slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(name, "vault:") })
	if reads || in.ScriptVault {
		if err := a.ensureVault(); err != nil {
			in.Vault = func(string, string) (string, error) {
				return "", fmt.Errorf("%s: %w", locales.ProblemVaultLocked(), err)
			}
			return in
		}
	}
	if a.vault.loaded {
		in.Vault = slices.Clone(a.vault.secrets).Lookup
	}
	return in
}

func (a *app) openVault() {
	v := &a.vault
	v.open, v.editProblem, v.resetting, v.rows, v.scriptsDraft = true, "", false, nil, v.scripts
	if a.ensureVault() != nil {
		return
	}
	for _, s := range v.secrets {
		v.rows = append(v.rows, vaultRow{name: s.Name, value: s.Value, domains: strings.Join(s.Domains, ", ")})
	}
}

func (a *app) saveVault() {
	v := &a.vault
	var secrets vault.Secrets
	seen := map[string]bool{}
	for _, row := range v.rows {
		name := strings.TrimSpace(row.name)
		if name == "" && row.value == "" && row.domains == "" {
			continue
		}
		if name == "" || seen[name] || strings.ContainsAny(name, "{} ") {
			v.editProblem = locales.SecretNamesRules()
			return
		}
		seen[name] = true
		var domains []string
		for d := range strings.SplitSeq(row.domains, ",") {
			if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
				domains = append(domains, d)
			}
		}
		secrets = append(secrets, vault.Secret{Name: name, Value: row.value, Domains: domains})
	}
	if err := a.writeVault(secrets); err != nil {
		v.editProblem = locales.SaveFailedWith(err.Error())
		return
	}
	v.open, v.scripts = false, v.scriptsDraft
	a.persistSettings()
	a.done(locales.VaultSaved(len(secrets)))
}

// writeVault seals and saves the secrets and makes them the ones in use.
func (a *app) writeVault(secrets vault.Secrets) error {
	v := &a.vault
	data, err := vault.Seal(v.key, secrets)
	if err == nil {
		err = a.file(v.path).Write(data)
	}
	if err == nil {
		v.secrets = secrets
	}
	return err
}

// resetVault deletes a vault nobody can open, so a new one can start.
func (a *app) resetVault() {
	v := &a.vault
	if err := os.Remove(v.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		v.problem = err.Error()
		return
	}
	a.file(v.path).Read() // the vault is gone, so a new one may be written
	v.loaded, v.problem, v.resetting = false, "", false
	a.openVault()
}

// vaultRowEditor is one secret's fields. The rows are made anew as the list
// grows or shrinks, never while a field is typed in: each row's fields are
// their own signals, kept in step with the draft.
func (v *vaultState) rowEditor(i int) {
	t := ui.Untrack(ui.Current().Theme)
	r := &v.rows[i]
	ui.Row().Key(i).Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Basis(0), style.Grow(1), style.MinWidth(0)).Children(func() {
			uikit.Input(bindField(&r.name)).Placeholder("api_token").Label(locales.SecretName(i+1)).Style(style.Width(style.Fill), style.MinWidth(0))
		})
		ui.Box().Style(style.Basis(0), style.Grow(2), style.MinWidth(0)).Children(func() {
			uikit.Input(bindField(&r.value)).Placeholder(locales.Value()).
				Password(derive(func() bool { return !v.rows[i].revealed }).Get).
				Label(locales.SecretValue(i+1)).Style(style.Width(style.Fill), style.MinWidth(0))
		})
		ui.Box().Style(style.Basis(0), style.Grow(2), style.MinWidth(0)).Children(func() {
			uikit.Input(bindField(&r.domains)).Placeholder(locales.AnyHostOrApiExample()).Label(locales.AllowedDomains(i+1)).Style(style.Width(style.Fill), style.MinWidth(0))
		})
		label := derive(func() string {
			if v.rows[i].revealed {
				return locales.SecretRow(locales.Hide(), i+1)
			}
			return locales.SecretRow(locales.Reveal(), i+1)
		}).Get
		uikit.Tip(uikit.ToolbarButton("", "", false).Label(label), label).Style(style.Width(uikit.HeightControl), style.Padding(0), style.Justify(style.Center)).Children(func() {
			ui.Show(func() bool { return v.rows[i].revealed }, func() {
				ui.Icon(hideIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
			}, func() {
				ui.Icon(lucide.Eye()).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
			})
		}).OnClick(act(func() { v.rows[i].revealed = !v.rows[i].revealed }))
		uikit.IconButton(locales.RemoveSecret(i+1), locales.RemoveSecret(i+1), closeIcon).
			OnClick(act(func() { v.rows = slices.Delete(v.rows, i, i+1) }))
	})
}

func (a *app) vaultModal(t *ui.Theme) {
	c := ui.Current()
	v := &a.vault
	size := c.Size()
	uikit.Modal(bindField(&v.open), locales.Vault2(), func() {
		uikit.DialogColumn(uikit.DialogLarge).Style(style.Height(func() float32 { return min(520, size.Get().Height-80) })).Children(func() {
			uikit.DialogTitle(locales.Vault2())
			uikit.Meta(locales.UseVaultNameInA())
			ui.Show(observeValue(func() bool { return v.problem != "" }).Get, func() {
				uikit.PaneScroll().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					uikit.Callout(uikit.CalloutDanger, v.problem, nil)
				})
				uikit.DialogFooter().Children(func() {
					uikit.SecondaryButton(locales.Close()).OnClick(act(func() { v.open = false }))
					ui.Show(observeField(&v.resetting).Get, func() {
						uikit.DestructiveButton(locales.DeleteAllSecretsAndStart()).OnClick(act(a.resetVault))
					}, func() {
						uikit.SecondaryButton(locales.ResetVault()).OnClick(act(func() { v.resetting = true }))
					})
				})
			}, func() {
				where := locales.EncryptedKeyCredentialStore()
				if v.keyInFile {
					where = locales.EncryptedKeyNoStore(v.keyPath)
				}
				uikit.Meta(where)
				// The rows' scroll leaves the same room at its end for its bar.
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.PaddingEnd(t.Space(uikit.SpaceM))).Children(func() {
					for i, label := range []string{locales.VaultNameColumn(), locales.VaultValueColumn(), locales.VaultDomainsColumn()} {
						grow := float32(2)
						if i == 0 {
							grow = 1
						}
						ui.Box().Style(style.Basis(0), style.Grow(grow), style.MinWidth(0)).Children(func() {
							uikit.Label(label).Style(style.Width(style.Fill), style.Padding(0, t.Space(uikit.SpaceM)))
						})
					}
					ui.Box().Style(style.Width(2*uikit.HeightControl + t.Space(uikit.SpaceM))) // the two row buttons and the gap between them
				})
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.PaddingEnd(t.Space(uikit.SpaceM))).Children(func() {
					ui.DynamicOn(observeValue(func() int { return len(v.rows) }).Get, func(n int) {
						for i := range n {
							v.rowEditor(i)
						}
						uikit.SecondaryButton(locales.AddSecret()).OnClick(act(func() {
							v.rows = append(v.rows, vaultRow{})
						}))
					})
				})
				uikit.Tip(uikit.Checkbox(bindField(&v.scriptsDraft), locales.LetScriptsUsePmVault()),
					locales.ScriptsCanThenReadAny())
				ui.Show(observeValue(func() bool { return v.editProblem != "" }).Get, func() {
					uikit.ErrorText(observeField(&v.editProblem).Get)
				})
				uikit.DialogFooter().Children(func() {
					uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { v.open = false }))
					uikit.PrimaryButton(locales.Save()).Label(locales.SaveVault()).OnClick(act(a.saveVault))
				})
			})
		})
	})
}
