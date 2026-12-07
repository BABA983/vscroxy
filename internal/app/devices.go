package app

import (
	"cmp"
	"github.com/baba983/vscroxy/internal/uikit"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/lan"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Device access is session-only. Neither consent nor the listener is restored
// from disk, so reopening the app cannot silently expose the proxy to the LAN.
type deviceSetup struct {
	open       bool
	ips        []string
	ip, port   string
	allowed    string
	consent    bool
	askUnknown bool
	platform   int
	problem    string
	gateway    *lan.Gateway
}

func deviceIPs() []string {
	var ips []string
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			prefix, err := netip.ParsePrefix(addr.String())
			if err != nil {
				continue
			}
			ip := prefix.Addr().Unmap()
			// IPv4 link-local works on a direct local network. IPv6 link-
			// local needs a device-specific zone, so do not advertise a URL
			// containing this computer's interface name to another device.
			if ip.IsGlobalUnicast() || (ip.Is4() && ip.IsLinkLocalUnicast()) {
				ips = append(ips, ip.String())
			}
		}
	}
	slices.SortFunc(ips, func(a, b string) int {
		left, right := netip.MustParseAddr(a), netip.MustParseAddr(b)
		if left.IsLinkLocalUnicast() != right.IsLinkLocalUnicast() {
			if left.IsLinkLocalUnicast() {
				return 1
			}
			return -1
		}
		return left.Compare(right) // IPv4 first; link-local only as a fallback
	})
	return slices.Compact(ips)
}

func (a *app) openDevices() {
	d := &a.deviceUI
	if d.gateway == nil {
		d.ips = deviceIPs()
		if !slices.Contains(d.ips, d.ip) {
			d.ip = ""
			if len(d.ips) > 0 {
				d.ip = d.ips[0]
			}
		}
		d.port = cmp.Or(d.port, "7891")
	}
	d.open = true
}

func (a *app) enableDevices() {
	d := &a.deviceUI
	if a.srv == nil || !a.srv.Running() {
		d.problem = locales.StartCaptureProxyFirst()
		return
	}
	if !d.consent {
		d.problem = locales.ConfirmTrustNetwork()
		return
	}
	port, err := strconv.Atoi(strings.TrimSpace(d.port))
	if err != nil || port < 1 || port > 65534 {
		d.problem = locales.ChoosePortRange()
		return
	}
	var ask func(netip.Addr) lan.Verdict
	if d.askUnknown {
		ask = a.askDevice
	}
	gateway, err := lan.Start(lan.Config{
		ListenAddr: net.JoinHostPort(d.ip, strconv.Itoa(port)), CertificateAddr: net.JoinHostPort(d.ip, strconv.Itoa(port+1)),
		ProxyAddr: a.srv.Addr(), SOCKSAddr: a.srv.SOCKSAddr(),
		Allowed: strings.Fields(d.allowed), Certificate: a.srv.CACertificate(), Ask: ask,
	})
	if err != nil {
		d.problem = err.Error()
		return
	}
	d.gateway, d.problem = gateway, ""
	a.done(locales.DeviceAccessEnabled(gateway.Addr()))
}

func (a *app) disableDevices() {
	d := &a.deviceUI
	a.answerDeviceAsk(lan.VerdictUndecided)
	if d.gateway != nil {
		err := d.gateway.Close()
		d.gateway = nil
		if err != nil {
			d.problem = err.Error()
		}
	}
	d.consent = false
	a.inform(locales.DeviceAccessOffLocalCapture())
}

// deviceAskTimeout is how long a prompt waits for an answer. A test may
// shorten it; the app always uses a minute.
var deviceAskTimeout = 60 * time.Second

// deviceAskRequest is one unknown device waiting for the reader's answer.
// The gateway's accept loop blocks on reply until the prompt answers or times
// out, so only one device is asked at a time.
type deviceAskRequest struct {
	addr  string
	reply chan lan.Verdict
}

// askDevice runs on the gateway's connection goroutine, never on the UI
// goroutine. It posts the prompt and waits for an explicit answer or a
// timeout; a second device while a prompt is open is refused for this
// connection only, so it can ask again on its next one.
func (a *app) askDevice(addr netip.Addr) lan.Verdict {
	request := &deviceAskRequest{addr: addr.String(), reply: make(chan lan.Verdict, 1)}
	a.deviceAskMu.Lock()
	if a.deviceAskPending != nil {
		a.deviceAskMu.Unlock()
		return lan.VerdictUndecided
	}
	a.deviceAskPending = request
	a.deviceAskMu.Unlock()
	a.dialogs.arrive(dialogDeviceAsk)
	a.invalidate()
	select {
	case verdict := <-request.reply:
		return verdict
	case <-time.After(deviceAskTimeout):
		a.deviceAskMu.Lock()
		if a.deviceAskPending == request {
			a.deviceAskPending = nil
		}
		a.deviceAskMu.Unlock()
		a.invalidate()
		return lan.VerdictUndecided
	}
}

// answerDeviceAsk resolves the open prompt. The UI owns the modal's open
// state; a timeout or Disable leaves it to close itself.
func (a *app) answerDeviceAsk(verdict lan.Verdict) {
	a.deviceAskMu.Lock()
	request := a.deviceAskPending
	a.deviceAskPending = nil
	a.deviceAskMu.Unlock()
	if request != nil {
		select {
		case request.reply <- verdict:
		default:
		}
	}
	a.deviceAskOpen = false
}

// deviceAskModal asks about one unknown device. Dismissing the dialog denies,
// as does the timeout in askDevice.
func (a *app) deviceAskModal(t *ui.Theme) {
	a.deviceAskMu.Lock()
	request := a.deviceAskPending
	a.deviceAskMu.Unlock()
	if request == nil {
		a.deviceAskOpen = false
		return
	}
	a.deviceAskOpen = true
	// Only one dialog stacks above the window at a time; the connection
	// prompt is urgent, so the device setup dialog steps aside.
	a.deviceUI.open = false
	uikit.Modal(&a.deviceAskOpen, locales.DeviceWantsToConnect(), func() {
		uikit.DialogColumn(uikit.DialogSmall).Children(func() {
			uikit.DialogTitle(locales.DeviceWantsToConnect())
			uikit.Body(locales.DeviceNotAllowed(request.addr))
			uikit.Hint(locales.DeviceAskTimeout())
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.Deny()).Clicked() {
					a.answerDeviceAsk(lan.VerdictDeny)
				}
				ui.Spacer()
				if uikit.PrimaryButton(locales.Allow()).Clicked() {
					a.answerDeviceAsk(lan.VerdictAllow)
				}
			})
		})
	})
	if !a.deviceAskOpen {
		a.answerDeviceAsk(lan.VerdictUndecided)
	}
}

func (a *app) devicesModal(t *ui.Theme) {
	c := ui.Current()
	d := &a.deviceUI
	if !d.open {
		return
	}
	if d.gateway != nil {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(time.Second)
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	uikit.Modal(&d.open, locales.ConnectADevice2(), func() {
		uikit.DialogColumn(uikit.DialogLarge).Height(min(510, height-80)).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				uikit.DialogTitle(locales.ConnectADevice2())
				ui.Spacer()
				if d.gateway == nil {
					uikit.Badge(locales.LanOff(), t.TextMuted)
				} else {
					uikit.Badge(locales.LanEnabled(), t.Accent)
				}
			})
			uikit.Hint(locales.SameWiFiLanOnly())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.Space2XL)), s.Align(s.Stretch)).Children(func() {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.ScrollView().Style(s.Basis(s.Percent(44)), s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Gap(t.Space(uikit.SpaceL)), s.Padding(0, t.Space(uikit.SpaceM), 0, t.Space(uikit.SpaceXS))).Children(func() {
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if d.gateway == nil {
						uikit.Body(locales.N1ChooseANetworkAddress()).FontWeight(500)
						ui.Form(func() {
							ui.Field(locales.Address(), func() {
								uikit.Select(&d.ip, d.ips).Label(locales.DeviceFacingAddress())
							})
							ui.Field(locales.Port(), func() {
								uikit.Input(&d.port).Width(82).Label(locales.LanProxyPort()).Placeholder("7891")
							})
						})
						if len(d.ips) == 0 {
							uikit.Callout(uikit.CalloutDanger, locales.NoActiveLanAddressConnect(), nil)
						}
						if ip, err := netip.ParseAddr(d.ip); err == nil && ip.IsLinkLocalUnicast() {
							uikit.Meta(locales.LinkLocalAddressTheDevice())
						}
						uikit.Meta(locales.ProxyPortAboveTheCertificate())
						uikit.Body(locales.N2AllowYourDeviceS()).FontWeight(500)
						uikit.TextArea(&d.allowed).Height(74).Font(uikit.FontMono).Radius(uikit.RadiusControl).Label(locales.AllowedDeviceAddresses()).Placeholder("192.168.1.42\nOne IP or CIDR per line")
						uikit.Meta(locales.FindItInTheDevice())
						uikit.Checkbox(&d.consent, locales.TrustNetworkAndDevices())
						uikit.Checkbox(&d.askUnknown, locales.AskWhenUnknownDevice())
						uikit.Meta(locales.AskUnknownDeviceHint())
					} else {
						uikit.Hint(locales.ProxyAddress())
						uikit.Heading(d.gateway.Addr()).Font(uikit.FontMono)
						if uikit.SecondaryButton(locales.CopyProxyAddress()).Clicked() {
							// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
							c.Services().WriteClipboard(d.gateway.Addr())
						}
						if a.srv != nil && a.srv.SOCKSAddr() != "" {
							uikit.Meta(locales.ThisAddressAcceptsHttpAnd())
						} else {
							uikit.Meta(locales.ThisAddressAcceptsAnHttp())
						}
						ui.Divider()
						uikit.Hint(locales.OpenOnYourDeviceTo())
						certificateURL := "http://" + d.gateway.CertificateAddr() + "/" + brand.CACertDownload
						uikit.Mono(certificateURL)
						if uikit.SecondaryButton(locales.CopyCertificateUrl()).Clicked() {
							c.Services().WriteClipboard(certificateURL)
						}
						uikit.Meta(locales.PublicCertificateOnlyTheSigning())
						ui.Divider()
						uikit.Body(locales.AllowedSources()).FontWeight(500)
						uikit.Hint(d.allowed).Font(uikit.FontMono)
						uikit.Meta(locales.DisableAccessBeforeChangingThe())
					}
				})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Basis(s.Percent(56)), s.Grow(1), s.MinWidth(0), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
					uikit.Tabs(&d.platform, "Device platform", locales.Ios(), locales.Android())
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceM)), s.Padding(0, t.Space(uikit.SpaceM), 0, 0)).Children(func() {
						switch d.platform {
						case 0:
							uikit.Heading(locales.SetUpIphoneIpad())
							uikit.Prose(locales.N1WiFiYourNetwork())
							uikit.Prose(locales.N2OpenTheCertificateUrl())
							uikit.Prose(locales.N3GeneralAboutCertificateTrust())
							uikit.Prose(locales.N4EnableSslProxyingFor())
						case 1:
							uikit.Heading(locales.SetUpAndroid())
							uikit.Prose(locales.N1EditYourWiFi())
							uikit.Prose(locales.N2DownloadTheCertificateUrl())
							uikit.Prose(locales.N3EnableSslProxyingFor())
							uikit.Hint(locales.ManyAndroid7AppsDo())
						}
					})
					if uikit.SecondaryButton(locales.ConfigureHttpsInspection()).Clicked() {
						d.open, a.sslOpen = false, true
					}
				})
			})
			if d.problem != "" {
				uikit.Callout(uikit.CalloutDanger, d.problem, nil)
			}
			uikit.DialogFooter().Children(func() {
				if d.gateway == nil {
					uikit.Meta(locales.OffByDefaultOnEvery())
				} else {
					uikit.Meta(locales.ClosingThisDialogKeepsAccess())
				}
				ui.Spacer()
				if uikit.SecondaryButton(locales.Diagnose()).Clicked() {
					d.open = false
					a.openDiagnostics(nil, diagnoseDevice)
				}
				if uikit.SecondaryButton(locales.LocalClientSetup()).Clicked() {
					d.open = false
					a.openClientSetup()
				}
				if uikit.SecondaryButton(locales.Close()).Clicked() {
					d.open = false
				}
				if d.gateway == nil {
					if uikit.PrimaryButton(locales.EnableDeviceAccess()).Disabled(a.srv == nil || !d.consent || d.ip == "" || strings.TrimSpace(d.allowed) == "").Clicked() {
						a.enableDevices()
					}
				} else if uikit.SecondaryButton(locales.DisableDeviceAccess()).Clicked() {
					a.disableDevices()
				}
			})
		})
	})
}
