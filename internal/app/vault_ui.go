package app

import (
	"errors"
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/vault"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// vaultKeyName is the vault key's entry in the system's credential store.
const vaultKeyName = "vault-key"

// credentials is where the vault key lives: the system's credential store,
// replaced in tests so they never touch the user's keychain.
var credentials interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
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
		return nil, false, fmt.Errorf("read the vault key: %w", err)
	}
	if key, err := os.ReadFile(v.keyPath); err == nil {
		return key, true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}
	if !create {
		return nil, false, errors.New("the vault key is missing from this system's credential store, so the vault cannot be opened")
	}
	key = vault.NewKey()
	if err := credentials.Set(vaultKeyName, key); err == nil {
		return key, false, nil
	} else if !errors.Is(err, errors.ErrUnsupported) {
		return nil, false, fmt.Errorf("keep the vault key: %w", err)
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
	in := a.inheritance(r.Collection)
	in.Environment, in.ScriptVault, in.Tokens = a.activeEnv, a.vault.scripts, &a.tokens
	in.Certificates = a.certificates.Clone()
	in.EnvironmentInitial = maps.Clone(a.activeEnvironment().Vars)
	in.Resolve = a.runResolver()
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
			in.Vault = func(string, string) (string, error) { return "", fmt.Errorf("the vault is locked: %w", err) }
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

func (a *app) vaultModal(t *ui.Theme) {
	c := ui.Current()
	v := &a.vault
	if !v.open {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	uikit.Modal(&v.open, locales.Vault2(), func() {
		uikit.DialogColumn(uikit.DialogLarge).Height(min(520, height-80)).Children(func() {
			uikit.DialogTitle(locales.Vault2())
			uikit.Meta(locales.UseVaultNameInA())
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if v.problem != "" {
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					uikit.Callout(uikit.CalloutDanger, v.problem, nil)
				})
				uikit.DialogFooter().Children(func() {
					if uikit.SecondaryButton(locales.Close()).Clicked() {
						v.open = false
					}
					if !v.resetting {
						if uikit.SecondaryButton(locales.ResetVault()).Clicked() {
							v.resetting = true
						}
					} else if uikit.DestructiveButton(locales.DeleteAllSecretsAndStart()).Clicked() {
						a.resetVault()
					}
				})
				return
			}
			where := locales.EncryptedKeyCredentialStore()
			if v.keyInFile {
				where = locales.EncryptedKeyNoStore(v.keyPath)
			}
			uikit.Meta(where)
			// The rows' scroll leaves the same side room for input focus rings.
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Padding(0, t.Space(uikit.SpaceM), 0, t.Space(uikit.SpaceXS))).Children(func() {
				for i, label := range []string{"NAME", "VALUE", "ALLOWED DOMAINS"} {
					grow := float32(2)
					if i == 0 {
						grow = 1
					}
					ui.Box().Style(style.Basis(0), style.Grow(grow), style.MinWidth(0)).Children(func() {
						uikit.Label(label).FillWidth().Padding(0, t.Space(uikit.SpaceM))
					})
				}
				ui.Box().Style(style.Width(76)) // the two row buttons and the gap between them
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Padding(0, t.Space(uikit.SpaceM), 0, t.Space(uikit.SpaceXS))).Children(func() {
				remove := -1
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i := range v.rows {
					r := &v.rows[i]
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Key(i).Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						ui.Box().Style(style.Basis(0), style.Grow(1), style.MinWidth(0)).Children(func() {
							uikit.Input(&r.name).Label(locales.SecretName(i + 1)).Placeholder("api_token").FillWidth().MinWidth(0)
						})
						ui.Box().Style(style.Basis(0), style.Grow(2), style.MinWidth(0)).Children(func() {
							value := uikit.Input(&r.value).Label(locales.SecretValue(i + 1)).Placeholder(locales.Value()).FillWidth().MinWidth(0)
							if !r.revealed {
								value.Password()
							}
						})
						ui.Box().Style(style.Basis(0), style.Grow(2), style.MinWidth(0)).Children(func() {
							uikit.Input(&r.domains).Label(locales.AllowedDomains(i + 1)).Placeholder(locales.AnyHostOrApiExample()).FillWidth().MinWidth(0)
						})
						label := locales.Reveal()
						if r.revealed {
							label = locales.Hide()
						}
						if uikit.Tip(uikit.SecondaryButton("◉").Label(locales.SecretRow(label, i+1)), locales.SecretRow(label, i+1)).Width(34).Padding(0).Clicked() {
							r.revealed = !r.revealed
						}
						if uikit.Tip(uikit.SecondaryButton("×").Label(locales.RemoveSecret(i+1)), locales.RemoveSecret(i+1)).Width(34).Padding(0).Clicked() {
							remove = i
						}
					})
				}
				if remove >= 0 {
					v.rows = slices.Delete(v.rows, remove, remove+1)
				}
				if uikit.SecondaryButton(locales.AddSecret()).Clicked() {
					v.rows = append(v.rows, vaultRow{})
				}
			})
			uikit.Tip(uikit.Checkbox(&v.scriptsDraft, locales.LetScriptsUsePmVault()),
				locales.ScriptsCanThenReadAny())
			if v.editProblem != "" {
				uikit.ErrorText(v.editProblem)
			}
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.Cancel()).Clicked() {
					v.open = false
				}
				if uikit.PrimaryButton(locales.Save()).Label(locales.SaveVault()).Clicked() {
					a.saveVault()
				}
			})
		})
	})
}
