package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/uikit"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// oauthState is the access token fetch in progress, if any, and the last
// failure, for the configuration with that key.
type oauthState struct {
	key     string
	busy    bool
	problem string
	cancel  context.CancelFunc
}

// oauthConfig is auth's OAuth 2.0 configuration as a request filed under
// collection sends it now.
func (a *app) oauthConfig(auth request.Auth, collection string) (request.Context, request.OAuth2, error) {
	in := a.sendContext(request.Request{Collection: collection, Auth: auth})
	cfg, err := in.OAuth2Config(auth, in.Values(a.activeVars()))
	return in, cfg, err
}

// oauthFields adds OAuth 2.0 fields to the authorization form and shows the
// token it has; the common form keeps all authorization labels aligned.
func (a *app) oauthFields(auth *request.Auth, collection string) {
	t := ui.Untrack(ui.Current().Theme)
	o := &auth.OAuth2
	if o.Grant == "" {
		o.Grant = request.Grants[0]
	}
	input := func(value *string, placeholder, label string) ui.Element {
		in := uikit.InputControl(bindField(value)).Placeholder(placeholder)
		el := in.Label(label)
		a.attachVariables(in, "oauth-"+label, value, label, collection, false, nil)
		return uikit.FieldFace(el)
	}
	password := func(value *string, placeholder, label string) ui.Element {
		in := uikit.InputControl(bindField(value)).Placeholder(placeholder).Password(true)
		el := in.Label(label)
		a.attachVariables(in, "oauth-"+label, value, label, collection, true, nil)
		return uikit.FieldFace(el)
	}
	grant := bindField(&o.Grant)
	interactive := derive(func() bool {
		grant := o.Grant
		return grant == request.GrantAuthorizationCodePKCE || grant == request.GrantAuthorizationCode || grant == request.GrantImplicit
	})

	ui.Field(locales.GrantType(), func() {
		uikit.SelectLabels(grant, request.Grants, optionLabel).Style(style.Width(uikit.WidthWide))
	})
	ui.Show(interactive, func() {
		ui.Field(locales.AuthorizationUrl(), func() {
			input(&o.AuthURL, "https://login.example.com/authorize", "Authorization URL")
		})
	})
	ui.Show(observeValue(func() bool { return o.Grant != request.GrantImplicit }), func() {
		ui.Field(locales.AccessTokenUrl(), func() {
			input(&o.TokenURL, "https://login.example.com/token", "Access token URL")
		})
	})
	ui.Field(locales.ClientId(), func() { input(&o.ClientID, "", "Client ID") })
	ui.Field(locales.ClientSecret(), func() {
		password(&o.ClientSecret, "{{vault:client_secret}}, empty for a public client", "Client secret")
	})
	ui.Field(locales.Scope(), func() { input(&o.Scope, locales.SpaceSeparatedOptional(), "Scope") })
	ui.Show(observeValue(func() bool { return o.Grant == request.GrantPassword }), func() {
		ui.Field(locales.Username(), func() { input(&o.Username, "", "Username") })
		ui.Field(locales.Password(), func() { password(&o.Password, "", "Password") })
	})
	ui.Show(interactive, func() {
		ui.Field(locales.CallbackUrl(), func() {
			input(&o.RedirectURL, "http://127.0.0.1 on any free port", "Callback URL")
		}).Description(locales.RegisterItWithTheProvider())
	})
	ui.Field(locales.ClientAuthentication(), func() {
		clientAuth := ui.NewSignal(clientAuthLabel(o.ClientAuth))
		settingWatch(clientAuth, func(v string) {
			o.ClientAuth = clientAuthValue(v)
			changed()
		})
		uikit.SelectLabels(clientAuth, []string{"Basic header", "In body"}, optionLabel).Style(style.Width(uikit.WidthField))
	})
	ui.Field(locales.HeaderPrefix(), func() {
		input(&o.HeaderPrefix, locales.Bearer(), "Header prefix").Style(style.Width(150))
	})

	status := func() (string, style.Color) {
		in, cfg, err := a.oauthConfig(*auth, collection)
		s := &a.oauth
		text, color := locales.NoAccessTokenYet(), style.Palette.TextMuted
		if err != nil {
			text, color = err.Error(), style.Palette.Danger
		} else if tok, ok := in.Tokens.Peek(cfg); ok {
			switch {
			case tok.Fresh(time.Now()) && tok.Expiry.IsZero():
				text, color = locales.AccessTokenReady(), style.Palette.Success
			case tok.Fresh(time.Now()):
				text, color = locales.AccessTokenReadyExpires(tok.Expiry.Format("15:04:05")), style.Palette.Success
			case tok.Refresh != "":
				text = locales.AccessTokenExpiredTheNext2()
			case !oauthInteractive(o.Grant):
				text = locales.AccessTokenExpiredTheNext()
			default:
				text, color = locales.AccessTokenExpiredGetA(), style.Palette.Danger
			}
			if tok.Scope != "" {
				text += locales.ScopeNote(tok.Scope)
			}
		} else if !oauthInteractive(o.Grant) {
			text = locales.NoAccessTokenYetThe()
		}
		if s.key == cfg.Key() && s.busy {
			text, color = locales.GettingAnAccessToken(), style.Palette.TextMuted
			if oauthInteractive(o.Grant) {
				text = locales.WaitingForTheSignIn()
			}
		} else if s.key == cfg.Key() && s.problem != "" {
			text, color = s.problem, style.Palette.Danger
		}
		return text, color
	}
	busy := func() bool {
		_, cfg, _ := a.oauthConfig(*auth, collection)
		return a.oauth.key == cfg.Key() && a.oauth.busy
	}
	ui.Field(locales.AccessToken(), func() {
		uikit.Caption(derive(func() string { text, _ := status(); return text }).Get).Selectable().Style(
			style.Dynamic(func() style.Attr { _, color := status(); return style.TextColor(color) }),
		)
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			ui.Show(derive(busy), func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { a.oauth.cancel() }))
			})
			disabled := derive(func() bool {
				if _, _, err := a.oauthConfig(*auth, collection); err != nil {
					return true
				}
				return busy()
			}).Get

			uikit.SecondaryButton(locales.ClearToken()).Disabled(disabled).OnClick(act(func() {
				in, cfg, _ := a.oauthConfig(*auth, collection)
				in.Tokens.Clear(cfg)
				a.oauth.problem = ""
			}))
			uikit.SecondaryButton(locales.GetNewAccessToken()).Disabled(disabled).OnClick(act(func() {
				in, cfg, _ := a.oauthConfig(*auth, collection)
				a.newAccessToken(in, cfg)
			}))
		})
	})
}

// oauthInteractive says whether a grant signs in through the browser.
func oauthInteractive(grant string) bool {
	return grant == request.GrantAuthorizationCodePKCE || grant == request.GrantAuthorizationCode || grant == request.GrantImplicit
}

// clientAuthLabel and clientAuthValue translate the stored client
// authentication to the words the select shows, and back.
func clientAuthLabel(value string) string {
	if value == "Body" {
		return "In body"
	}
	return "Basic header"
}

func clientAuthValue(label string) string {
	if label == "In body" {
		return "Body"
	}
	return ""
}

// savedOAuthTokens lists the tokens kept sealed on this machine. A refresh
// uses the token's saved configuration; delete removes only the token.
func (a *app) savedOAuthTokens() {
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		uikit.BodyStrong(locales.SavedAccessTokens()).Style(style.TextColor(style.Palette.Text))
		ui.Show(derive(func() bool { return a.ensureOAuthTokens() != nil }), func() {
			uikit.ErrorText(derive(func() string {
				if err := a.ensureOAuthTokens(); err != nil {
					return locales.TokenStoreProblem(err.Error())
				}
				return ""
			}).Get).Style(style.MaxLines(3))
		})
		ui.Show(derive(func() bool { return a.ensureOAuthTokens() == nil && len(a.tokens.All()) == 0 }), func() {
			uikit.Meta(locales.NoSavedAccessTokens())
		})
		// A token's status and the fetch in flight both move, so the list is
		// made again as either changes; its rows hold no field.
		ui.DynamicOn(derive(func() string {
			var b strings.Builder
			for _, tok := range a.tokens.All() {
				fmt.Fprintf(&b, "%s\x00%s\x01", tok.Key, tokenStatus(tok))
			}
			fmt.Fprintf(&b, "%s\x00%t\x00%s", a.oauth.key, a.oauth.busy, a.oauth.problem)
			return b.String()
		}).Get,

			func(string) {
				if a.ensureOAuthTokens() != nil {
					return
				}
				tokens := a.tokens.All()
				ui.For(tokens, func(tok request.Token) string { return tok.Key }, func(tok request.Token) {
					ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceHair)), style.Padding(t.Space(uikit.SpaceXS), 0)).Children(func() {
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
							uikit.Body(cmpOr(tok.Label, tok.Key)).Style(style.TextColor(style.Palette.Text), style.Grow(1), style.SingleLine(true))
							uikit.Meta(maskToken(tok.Access)).Style(style.Font(uikit.FontMono))
						})
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
							uikit.Meta(derive(func() string { return tokenStatus(tok) }).Get).Style(style.Grow(1), style.SingleLine(true))
							busy := observeValue(func() bool { return a.oauth.key == tok.Key && a.oauth.busy }).Get
							uikit.SecondaryButton(locales.Refresh()).Disabled(busy).OnClick(act(func() {
								a.refreshSavedToken(tok.Key)
							}))
							uikit.SecondaryButton(locales.Delete()).Disabled(busy).OnClick(act(func() {
								a.deleteSavedToken(tok.Key)
							}))
						})
					})
				})
			})
	})
}

func tokenStatus(tok request.Token) string {
	now := time.Now()
	switch {
	case tok.Fresh(now) && tok.Expiry.IsZero():
		return locales.TokenReady()
	case tok.Fresh(now):
		return locales.TokenExpiresAt(tok.Expiry.Format("15:04:05"))
	case tok.Refresh != "":
		return locales.TokenExpiredRefreshAvailable()
	default:
		return locales.TokenExpired()
	}
}

func maskToken(access string) string {
	if len(access) <= 8 {
		return "…"
	}
	return access[:4] + "…" + access[len(access)-4:]
}

// refreshSavedToken renews one kept token. The token's saved configuration
// supplies the client and URLs; an interactive token may open the browser.
func (a *app) refreshSavedToken(key string) {
	var found request.Token
	ok := false
	for _, t := range a.tokens.All() {
		if t.Key == key {
			found, ok = t, true
			break
		}
	}
	if !ok {
		return
	}
	if a.srv == nil || !a.srv.Running() {
		a.warn(locales.TokenRequestThroughProxy())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	s := &a.oauth
	*s = oauthState{key: key, busy: true, cancel: cancel}
	srv := a.srv
	refresh := func() {
		_, err := a.tokens.Refresh(ctx, key, request.ProxySender(ctx, srv), mygo.Shell.OpenExternal)
		apply := func() {
			if s.key != key {
				return
			}
			s.busy = false
			if err != nil {
				s.problem = locales.TokenRefreshFailed(err.Error())
				return
			}
			a.done(locales.TokenRefreshed(found.Label))
		}
		if a.win == nil {
			apply()
			return
		}
		a.win.Update(apply)
	}
	if a.win == nil {
		defer cancel()
		refresh()
		return
	}
	go guarded(func() { defer cancel(); refresh() })
}

func (a *app) deleteSavedToken(key string) {
	if !a.tokens.Delete(key) {
		return
	}
	if a.oauth.key == key {
		a.oauth = oauthState{}
	}
	a.done(locales.TokenDeleted())
}

// newAccessToken gets a token through the proxy, so the exchange is
// captured too, signing in through the browser when the grant needs it.
func (a *app) newAccessToken(in request.Context, cfg request.OAuth2) {
	s := &a.oauth
	if a.srv == nil || !a.srv.Running() {
		*s = oauthState{key: cfg.Key(), problem: locales.TokenRequestThroughProxy()}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	*s = oauthState{key: cfg.Key(), busy: true, cancel: cancel}
	srv, tokens := a.srv, in.Tokens
	go guarded(func() {
		defer cancel()
		_, err := tokens.New(ctx, cfg, request.ProxySender(ctx, srv), mygo.Shell.OpenExternal)
		a.win.Update(func() {
			if s.key != cfg.Key() {
				return
			}
			s.busy = false
			if err != nil {
				s.problem = locales.NoAccessTokenWith(err.Error())
				return
			}
			a.done(locales.NewAccessToken(cfg.TokenURL))
		})
	})
}
