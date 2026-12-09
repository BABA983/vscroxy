package app

import (
	"cmp"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/google/uuid"
)

type mqttTopicRow struct {
	qos            string
	retainHandling string
	subscriptionID float64
	idText         string
}

type mqttPublishDraft struct {
	message       request.MQTTMessage
	qos           string
	expiry, alias float64
	expiryText    string
	aliasText     string
}

type mqttDocument struct {
	session *mqttSession
	// recorded is the session whose summary History already holds.
	recorded *mqttSession
	tab      int
	// selected indexes the filtered timeline.
	selected int
	problem  string

	version, willQoS                                 string
	keepAlive, connectTimeout                        float64
	sessionExpiry, receiveMaximum, maximumPacketSize float64
	willDelay, willExpiry                            float64
	keepAliveText, connectTimeoutText                string
	sessionExpiryText, receiveMaximumText            string
	maximumPacketText, willDelayText, willExpiryText string
	topicRows                                        []mqttTopicRow
	// These mirror document values for the widgets. They are written back
	// only when the user changes them, so merely opening a saved document
	// does not dirty it.
	cleanStart, autoReconnect bool
	authType, willType        string
	topicSubscribe            []bool
	synced                    bool

	publish           mqttPublishDraft
	messagePick       string
	messageIndex      int
	payloadEditor     *editor.State
	payloadFor        string
	payloadType       string
	willPayloadEditor *editor.State
	willPayloadFor    string
	willPayloadType   string

	query       string
	fuzzyGen    uint64 // bumped on reconnect: a new session restarts at seq 1
	payloadView int
	reader      *editor.State
	readerKey   string
	readerText  string
	// split is the list's width beside the detail; stackShare is its share
	// of the response pane's height when a narrow pane stacks them.
	split       float32
	stackShare  float32
	initialized bool
}

func (d *requestDocument) mqttState() *mqttDocument {
	if d.mqttUI == nil {
		d.mqttUI = &mqttDocument{split: 240, stackShare: 40, messagePick: "New message", messageIndex: -1}
	}
	d.ensureMQTT()
	if !d.mqttUI.synced {
		d.mqttUI.authType = cmp.Or(d.auth.Type, "None")
	}
	d.mqttUI.sync(&d.mqttConfig)
	return d.mqttUI
}

// ensureMQTT gives a brand-new document usable defaults. A saved document is
// left exactly as loaded: an empty MQTT 5 client ID is valid (the broker
// assigns one), and MQTT 3.1.1 generates an ID at connect time instead of
// rewriting the document.
func (d *requestDocument) ensureMQTT() {
	c := &d.mqttConfig
	if c.Version != 0 || d.savedKey != "" || d.assetID != "" {
		return
	}
	clean, auto := true, true
	*c = request.MQTTConfig{Version: request.MQTT5, KeepAlive: 60, ConnectTimeoutMs: 10000,
		CleanStart: &clean, AutoReconnect: &auto}
	// A new document starts on the HTTP URL; an MQTT page must not show
	// https: above a broker URL. Only the untouched default changes, so a
	// URL the user clears stays empty.
	if d.composeURL == "https://" {
		d.composeURL = "mqtts://"
	}
}

func newMQTTClientID() string {
	return brand.Name + "-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
}

func (u *mqttDocument) stop() {
	if u.session != nil {
		u.session.stop()
	}
}

func (u *mqttDocument) sync(c *request.MQTTConfig) {
	u.version = request.MQTTVersionLabel(c.Version)
	if !u.synced {
		// The form's numbers are the reader's draft once they can type in
		// it: a tick must not put the saved value back under their caret.
		u.keepAlive, u.connectTimeout = float64(c.KeepAlive), float64(c.ConnectTimeoutMs)
		u.sessionExpiry, u.receiveMaximum = float64(c.Properties.SessionExpiry), float64(c.Properties.ReceiveMaximum)
		u.maximumPacketSize = float64(c.Properties.MaximumPacketSize)
		u.willDelay, u.willExpiry = float64(c.Will.Properties.WillDelay), float64(c.Will.Properties.MessageExpiry)
		u.cleanStart, u.autoReconnect = c.CleanStartEnabled(), c.AutoReconnects()
		u.willType = cmp.Or(c.Will.Type, "text")
		u.keepAliveText, u.connectTimeoutText = strconv.Itoa(c.KeepAlive), strconv.Itoa(c.ConnectTimeoutMs)
		u.sessionExpiryText, u.receiveMaximumText = strconv.Itoa(c.Properties.SessionExpiry), strconv.Itoa(c.Properties.ReceiveMaximum)
		u.maximumPacketText = strconv.Itoa(c.Properties.MaximumPacketSize)
		u.willDelayText, u.willExpiryText = strconv.Itoa(c.Will.Properties.WillDelay), strconv.Itoa(c.Will.Properties.MessageExpiry)
	}
	if u.willQoS == "" {
		u.willQoS = strconv.Itoa(int(c.Will.QoS))
	}
	if len(u.topicRows) != len(c.Topics) {
		u.topicRows = make([]mqttTopicRow, len(c.Topics))
	}
	if len(u.topicSubscribe) != len(c.Topics) {
		u.topicSubscribe = make([]bool, len(c.Topics))
	}
	for i := range c.Topics {
		row := &u.topicRows[i]
		if row.qos == "" {
			row.qos = strconv.Itoa(int(c.Topics[i].QoS))
			row.idText = strconv.Itoa(c.Topics[i].SubscriptionIdentifier)
		}
		if row.retainHandling == "" {
			row.retainHandling = strconv.Itoa(int(c.Topics[i].RetainHandling))
		}
		if !u.synced {
			row.subscriptionID = float64(c.Topics[i].SubscriptionIdentifier)
			u.topicSubscribe[i] = c.Topics[i].Subscribe == nil || *c.Topics[i].Subscribe
		}
	}
	u.synced = true
	if u.publish.qos == "" {
		u.publish.qos = "0"
	}
	if u.publish.message.Type == "" {
		u.publish.message.Type = "text"
	}
	if u.messageIndex >= len(c.Messages) {
		u.messageIndex = -1
	}
	if !u.initialized {
		u.initialized = true
		if len(c.Messages) > 0 {
			u.loadMessage(c.Messages[0], 0)
			u.messagePick = mqttMessageLabel(c.Messages, 0)
		}
	}
}

// addTopic appends a filter and its row state.
func (u *mqttDocument) appendTopic(c *request.MQTTConfig) {
	if len(c.Topics) >= 128 {
		return
	}
	subscribe := true
	c.Topics = append(c.Topics, request.MQTTTopic{Name: "", Subscribe: &subscribe})
	u.topicRows = append(u.topicRows, mqttTopicRow{qos: "0", retainHandling: "0", idText: "0"})
	u.topicSubscribe = append(u.topicSubscribe, true)
}

// removeTopic drops one filter and its row state.
func (u *mqttDocument) removeTopic(c *request.MQTTConfig, i int) {
	if i < 0 || i >= len(c.Topics) {
		return
	}
	c.Topics = slices.Delete(c.Topics, i, i+1)
	if i < len(u.topicRows) {
		u.topicRows = slices.Delete(u.topicRows, i, i+1)
	}
	if i < len(u.topicSubscribe) {
		u.topicSubscribe = slices.Delete(u.topicSubscribe, i, i+1)
	}
}

func (u *mqttDocument) newMessage() {
	u.publish = mqttPublishDraft{qos: "0", message: request.MQTTMessage{Type: "text"}, expiryText: "0", aliasText: "0"}
	u.messageIndex = -1
	u.messagePick = "New message"
	u.payloadEditor, u.payloadFor = nil, ""
}

func (u *mqttDocument) loadMessage(m request.MQTTMessage, index int) {
	m.Properties.UserProperties = slices.Clone(m.Properties.UserProperties)
	u.publish = mqttPublishDraft{message: m, qos: strconv.Itoa(int(m.QoS)),
		expiry: float64(m.Properties.MessageExpiry), alias: float64(m.Properties.TopicAlias),
		expiryText: strconv.Itoa(m.Properties.MessageExpiry), aliasText: strconv.Itoa(m.Properties.TopicAlias)}
	u.messageIndex = index
	u.payloadEditor, u.payloadFor = nil, ""
}

func (u *mqttDocument) draftMessage() request.MQTTMessage {
	m := u.publish.message
	// The payload editor owns the text while the tab shows it.
	if u.payloadEditor != nil {
		m.Payload = u.payloadEditor.Buffer.String()
	}
	m.QoS = mqttQoS(u.publish.qos)
	m.Properties.MessageExpiry = int(u.publish.expiry)
	m.Properties.TopicAlias = int(u.publish.alias)
	return m
}

func (u *mqttDocument) saveMessage(c *request.MQTTConfig) {
	m := u.draftMessage()
	m.Properties.UserProperties = slices.Clone(m.Properties.UserProperties)
	if u.messageIndex >= 0 && u.messageIndex < len(c.Messages) {
		c.Messages[u.messageIndex] = m
	} else {
		if len(c.Messages) >= 128 {
			return
		}
		c.Messages = append(c.Messages, m)
		u.messageIndex = len(c.Messages) - 1
	}
	u.messagePick = mqttMessageLabel(c.Messages, u.messageIndex)
}

func (u *mqttDocument) deleteMessage(c *request.MQTTConfig) {
	if u.messageIndex < 0 || u.messageIndex >= len(c.Messages) {
		return
	}
	c.Messages = slices.Delete(c.Messages, u.messageIndex, u.messageIndex+1)
	u.newMessage()
}

// mqttQoS maps one of the QoS select's fixed values. The select cannot
// produce another value, so there is no out-of-range input to clamp here.
func mqttQoS(value string) byte {
	switch value {
	case "1":
		return 1
	case "2":
		return 2
	default:
		return 0
	}
}

func mqttMessageLabel(messages []request.MQTTMessage, i int) string {
	return locales.IterationName(i+1, cmp.Or(messages[i].Name, messages[i].Topic, "Untitled message"))
}

// mqttQoSLabel names a QoS level in the select that chooses one, as Postman
// spells it out rather than leaving a bare digit.
func mqttQoSLabel(value string) string {
	return locales.QosLevel(value)
}

// mqttRetainLabel says what a subscription does with retained messages.
func mqttRetainLabel(value string) string {
	switch value {
	case "1":
		return locales.RetainSendIfNew()
	case "2":
		return locales.RetainDoNotSend()
	default:
		return locales.RetainSendAlways()
	}
}

// mqttVariableInput is variableInput with a placeholder, which the input
// must take before its field face wraps it.
func (a *app) mqttVariableInput(key string, value *string, placeholder, label, collection string) ui.Element {
	in := uikit.InputControl(bound(value)).Placeholder(placeholder)
	el := in.Label(label)
	a.attachVariables(in, key, value, label, collection, false, nil)
	return uikit.FieldFace(el)
}

// mqttEditor is the document's own tabs: connection, subscriptions, publish
// drafts and the last will.
func (a *app) mqttEditor(t *ui.Theme, d *requestDocument) {
	u := d.mqttState()
	width := a.editorPaneWidthAt(a.editorReqPane, draftPercent)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		protocolTabRow(&u.tab, locales.MqttEditorTabPrefix(), []string{
			locales.Connection(), locales.Subscriptions(), locales.Publish(), locales.LastWill(),
		}, width)
		ui.Show(see(func() bool { return u.problem != "" }), func() {
			uikit.ErrorText(see(func() string { return u.problem })).Style(style.MaxHeight(55), style.Padding(0, t.Space(uikit.SpaceL)))
		})
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			ui.DynamicOn(seeing(func() int { return u.tab }).Get, func(tab int) {
				switch tab {
				case 0:
					a.mqttConnectionTab(t, d, u)
				case 1:
					a.mqttSubscriptionsTab(t, d, u)
				case 2:
					a.mqttPublishTab(t, d, u)
				case 3:
					a.mqttWillTab(t, d, u)
				}
			})
		})
	})
}

func (a *app) mqttConnectionTab(t *ui.Theme, d *requestDocument, u *mqttDocument) {
	c1 := &d.mqttConfig
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceXL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
		uikit.SettingsGroup(locales.Broker(), func() {
			uikit.SettingsRow(locales.Protocol(), func() ui.Element {
				version := bound(&u.version)
				ui.Watch(version.Get, func(value, before string) {
					if value == before {
						return
					}
					c1.Version = request.MQTT5
					if value == "MQTT 3.1.1" {
						c1.Version = request.MQTT311
					}
					changed()
				})
				sel := uikit.Select(version, []string{"MQTT 3.1.1", "MQTT 5.0"}).Label(locales.Protocol()).Style(style.Width(uikit.WidthField))
				uikit.Tip(sel, locales.PropertiesAndSubscriptionOptionsNeed())
				return sel
			}, "")
			uikit.SettingsRow(locales.ClientId(), func() ui.Element {
				return ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					in := a.mqttVariableInput("mqtt-client-id", &c1.ClientID, locales.BrokerAssignsOne(), locales.MqttClientId(), d.composeCollection).
						Style(style.Grow(1), style.MinWidth(0))
					uikit.Tip(in, locales.Mqtt50MayLeave())
					uikit.SecondaryButton(locales.Generate()).OnClick(act(func() {
						c1.ClientID = newMQTTClientID()
					}))
				})
			}, "")
			uikit.SettingsRow(locales.Credentials(), func() ui.Element {
				auth := bound(&u.authType)
				ui.Watch(auth.Get, func(value, before string) {
					if value != before {
						d.auth.Type = value
						changed()
					}
				})
				sel := uikit.SelectLabels(auth, []string{"None", "Basic", "Inherit"}, optionLabel).
					Label(locales.MqttCredentials()).Style(style.Width(uikit.WidthField), style.Height(uikit.HeightControl))
				uikit.Tip(sel, locales.BasicBecomesTheMqttUsername())
				return sel
			}, "")
			ui.Show(seeing(func() bool { return d.auth.Type == "Basic" }), func() {
				uikit.SettingsRow(locales.Username(), func() ui.Element {
					return a.variableInput("mqtt-username", &d.auth.Username, locales.MqttUsername(), d.composeCollection).Style(style.Grow(1), style.MinWidth(0))
				}, "")
				uikit.SettingsRow(locales.Password(), func() ui.Element {
					return a.variablePasswordInput("mqtt-password", &d.auth.Password, locales.MqttPassword(), d.composeCollection).Style(style.Grow(1), style.MinWidth(0))
				}, "")
			})
			uikit.SettingsRow(locales.Session(), func() ui.Element {
				return ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
					clean := ui.NewSignal(u.cleanStart)
					settingWatch(clean, func(value bool) {
						u.cleanStart = value
						cleanStart := value
						c1.CleanStart = &cleanStart
						changed()
					})
					uikit.Checkbox(clean, locales.CleanStartSession())
					reconnect := ui.NewSignal(u.autoReconnect)
					settingWatch(reconnect, func(value bool) {
						u.autoReconnect = value
						autoReconnect := value
						c1.AutoReconnect = &autoReconnect
						changed()
					})
					sw := uikit.Checkbox(reconnect, locales.ReconnectAfterDrop())
					uikit.Tip(sw, locales.AReconnectReAppliesThe())
				})
			}, "")
			uikit.SettingsRow(locales.KeepAlive(), func() ui.Element {
				keepAlive := bound(&u.keepAlive)
				return uikit.NumberField(bound(&u.keepAliveText), keepAlive, 0, 65535, 1, "s", locales.KeepAliveInSeconds(), "",
					func() { c1.KeepAlive = int(keepAlive.Peek()) })
			}, locales.Seconds0DisablesKeepAlive())
			uikit.SettingsRow(locales.ConnectTimeout(), func() ui.Element {
				connectTimeout := bound(&u.connectTimeout)
				return uikit.NumberField(bound(&u.connectTimeoutText), connectTimeout, 0, 600000, 100, "ms",
					locales.ConnectTimeoutInMilliseconds(), locales.MsForTcpTlsWebsocket(),
					func() { c1.ConnectTimeoutMs = int(connectTimeout.Peek()) })
			}, "")
			uikit.SettingsRow(locales.Tls(), func() ui.Element {
				verify := ui.NewSignal(a.inheritance(d.composeCollection).InheritSettings(d.settings).Verifies())
				settingWatch(verify, func(value bool) {
					d.setVerify(value)
					changed()
				})
				sw := uikit.Switch(verify).Label(locales.VerifyBrokerCertificate())
				uikit.Tip(sw, locales.MqttsAndWssVerifyThe())
				return sw
			}, "")
			ui.Show(see(func() bool { return !a.inheritance(d.composeCollection).InheritSettings(d.settings).Verifies() }), func() {
				uikit.Callout(uikit.CalloutWarning, locales.CertificateVerificationIsOffThis3(), nil)
			})
		})
		ui.Show(seeing(func() bool { return c1.Version == request.MQTT5 }), func() {
			mqttConnectPropertiesEditor(t, u, c1)
		})
	})
}

func mqttConnectPropertiesEditor(t *ui.Theme, u *mqttDocument, c1 *request.MQTTConfig) {
	uikit.SettingsGroup(locales.Mqtt50ConnectProperties(), func() {
		uikit.SettingsRow(locales.SessionExpiry(), func() ui.Element {
			sessionExpiry := bound(&u.sessionExpiry)
			return uikit.NumberField(bound(&u.sessionExpiryText), sessionExpiry, 0, 4294967295, 1, "s",
				locales.MqttSessionExpiryInSeconds(), "",
				func() { c1.Properties.SessionExpiry = int(sessionExpiry.Peek()) })
		}, locales.Seconds0EndsTheSession())
		uikit.SettingsRow(locales.ReceiveMaximum(), func() ui.Element {
			receiveMaximum := bound(&u.receiveMaximum)
			return uikit.NumberField(bound(&u.receiveMaximumText), receiveMaximum, 0, 65535, 1, "",
				locales.MqttReceiveMaximum(), locales.N0LeavesTheBrokerS(),
				func() { c1.Properties.ReceiveMaximum = int(receiveMaximum.Peek()) })
		}, "")
		uikit.SettingsRow(locales.MaximumPacket(), func() ui.Element {
			maximumPacketSize := bound(&u.maximumPacketSize)
			return uikit.NumberField(bound(&u.maximumPacketText), maximumPacketSize, 0, 268435455, 1, "B",
				locales.MqttMaximumPacketSizeIn(), "",
				func() { c1.Properties.MaximumPacketSize = int(maximumPacketSize.Peek()) })
		}, locales.Bytes0Advertises1Mib())
		uikit.SettingsRow(locales.ResponseInformation(), func() ui.Element {
			return uikit.Checkbox(bound(&c1.Properties.RequestResponseInformation), locales.RequestResponseInformation())
		}, "")
		uikit.SettingsRowMultiline(locales.UserProperties(), func() ui.Element {
			return ui.Column().Children(func() { mqttPropertyEditor(t, &c1.Properties.UserProperties) })
		}, "")
	})
}

func (a *app) mqttSubscriptionsTab(t *ui.Theme, d *requestDocument, u *mqttDocument) {
	c1 := &d.mqttConfig
	// The count stays one line: a row with no room for it beside the three
	// actions wraps it below them rather than breaking "2 active" in two.
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.GapY(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
		uikit.LinkButton(locales.AddTopic()).OnClick(act(func() {
			u.appendTopic(c1)
		}))
		a.actionButton("request.mqtt-subscribe", locales.SubscribeListed())
		a.actionButton("request.mqtt-unsubscribe", locales.UnsubscribeAll())
		uikit.Meta(see(func() string {
			return locales.ActiveSubscriptions(len(u.session.snapshot().subscriptions))
		})).Style(style.SingleLine(true), style.NoShrink(true))
	})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		if len(c1.Topics) == 0 {
			uikit.Meta(locales.NoTopicFiltersYet())
		}
		ui.DynamicOn(seeing(func() int { return len(c1.Topics) }).Get, func(count int) {
			for i := range count {
				topic := &c1.Topics[i]
				row := &u.topicRows[i]
				ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Radius(uikit.RadiusControl), style.Background(style.Palette.Surface)).Children(func() {
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
						in := a.mqttVariableInput(fmt.Sprintf("mqtt-topic-%d", i), &topic.Name, locales.MqttTopicExample(), locales.TopicFilter(), d.composeCollection).
							Style(style.Grow(1), style.Basis(uikit.WidthField), style.MinWidth(uikit.WidthField))
						uikit.Tip(in, locales.TopicFiltersAcceptForOne())
						// The select's own 140-point minimum would keep the row
						// from fitting beside its four controls at 1280, so this
						// one takes the 84 its labels need.
						qos := bound(&row.qos)
						ui.Watch(qos.Get, func(value, before string) {
							if value != before {
								topic.QoS = mqttQoS(value)
								changed()
							}
						})
						uikit.SelectLabels(qos, []string{"0", "1", "2"}, mqttQoSLabel).Label(locales.TopicQos()).Style(style.Width(84), style.MinWidth(84))
						if i < len(u.topicSubscribe) {
							subscribe := bound(&u.topicSubscribe[i])
							ui.Watch(subscribe.Get, func(value, before bool) {
								if value != before {
									on := value
									topic.Subscribe = &on
									changed()
								}
							})
							uikit.Checkbox(subscribe, locales.OnConnect())
						}
						uikit.RowIconButton(locales.RemoveTopic(i+1), locales.RemoveThisTopicFilter(), closeIcon).OnClick(act(func() {
							u.removeTopic(c1, i)
						}))
					})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.GapY(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
						uikit.Checkbox(bound(&topic.NoLocal), locales.NoLocal())
						uikit.Checkbox(bound(&topic.RetainAsPublished), locales.RetainAsPublished())
						if c1.Version == request.MQTT5 {
							retain := bound(&row.retainHandling)
							ui.Watch(retain.Get, func(value, before string) {
								if value != before {
									topic.RetainHandling = mqttQoS(value)
									changed()
								}
							})
							uikit.SelectLabels(retain, []string{"0", "1", "2"}, mqttRetainLabel).Label(locales.RetainHandling()).Style(style.Width(180))
						}
					})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						uikit.Label(locales.SubscriptionId())
						subscriptionID := bound(&row.subscriptionID)
						uikit.NumberField(bound(&row.idText), subscriptionID, 0, 268435455, 1, "",
							locales.SubscriptionIdentifier(), "", func() { topic.SubscriptionIdentifier = int(subscriptionID.Peek()) })
					})
					if c1.Version == request.MQTT5 {
						uikit.Meta(locales.UserProperties()).Style(style.Padding(0, t.Space(uikit.SpaceM)), style.SingleLine(true))
						mqttPropertyEditor(t, &topic.UserProperties)
					}
				})
			}
		})
	})
}

func (a *app) mqttPublishTab(t *ui.Theme, d *requestDocument, u *mqttDocument) {
	c1 := &d.mqttConfig
	// A saved message, a new draft or a deletion changes the picker and the
	// fields together; typing in the fields changes neither.
	type publishShape struct {
		count  int
		index  int
		picked string
	}
	shape := seeing(func() publishShape {
		return publishShape{count: len(c1.Messages), index: u.messageIndex, picked: u.messagePick}
	})
	ui.DynamicOn(shape.Get, func(shape publishShape) {
		labels := []string{"New message"}
		for i := range c1.Messages {
			labels = append(labels, mqttMessageLabel(c1.Messages, i))
		}
		pick := ui.NewSignal(u.messagePick)
		ui.Watch(pick.Get, func(value, before string) {
			if value == before {
				return
			}
			u.messagePick = value
			index := slices.Index(labels, value)
			if index <= 0 {
				u.newMessage()
			} else {
				u.loadMessage(c1.Messages[index-1], index-1)
			}
			changed()
		})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			uikit.Select(pick, labels).Label(locales.SavedMqttMessage()).Style(style.Width(180))
			uikit.CompactButton(locales.New()).OnClick(act(func() {
				u.newMessage()
			}))
			uikit.CompactButton(locales.Save()).OnClick(act(func() {
				u.saveMessage(c1)
			}))
			uikit.CompactButton(locales.Delete()).OnClick(act(func() {
				u.deleteMessage(c1)
			}))
			ui.Spacer()
			a.primaryActionButton("request.mqtt-publish", locales.Publish())
		})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceXL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
			uikit.SettingsGroup(locales.Message(), func() {
				uikit.SettingsRow(locales.Name(), func() ui.Element {
					return uikit.Input(bound(&u.publish.message.Name)).Placeholder(locales.SavedMessageName()).Label(locales.MessageName())
				}, "")
				uikit.SettingsRow(locales.Topic(), func() ui.Element {
					return a.variableInput("mqtt-publish-topic", &u.publish.message.Topic, locales.PublishTopic(), d.composeCollection)
				}, "")
				uikit.SettingsRowMultiline(locales.Payload(), func() ui.Element {
					return ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
							payloadType := bound(&u.publish.message.Type)
							ui.Watch(payloadType.Get, func(value, before string) {
								if value != before {
									u.payloadEditor, u.payloadType = nil, ""
									changed()
								}
							})
							uikit.SelectLabels(payloadType, []string{"text", "json", "hex", "base64"}, optionLabel).Label(locales.PayloadEncoding()).Style(style.Width(uikit.WidthNarrow))
							uikit.SelectLabels(bound(&u.publish.qos), []string{"0", "1", "2"}, mqttQoSLabel).Label(locales.PublishQos()).Style(style.Width(90))
							uikit.Checkbox(bound(&u.publish.message.Retain), locales.RetainMessage())
						})
						language := "text"
						if u.publish.message.Type == "json" {
							language = "json"
						}
						if u.payloadType != language {
							u.payloadType, u.payloadEditor = language, nil
						}
						mqttPayloadEditor(&u.publish.message.Payload, &u.payloadEditor, &u.payloadFor, locales.MqttPublishPayload(), language, 160)
					})
				}, locales.N1MibMaximum())
			})
			if c1.Version == request.MQTT5 {
				a.mqttPublishPropertiesEditor(t, u, d.composeCollection)
			}
		})
	})
}

func (a *app) mqttPublishPropertiesEditor(t *ui.Theme, u *mqttDocument, collection string) {
	uikit.SettingsGroup(locales.Mqtt50PublishProperties(), func() {
		uikit.SettingsRow(locales.Format(), func() ui.Element {
			return uikit.Checkbox(bound(&u.publish.message.Properties.PayloadFormat), locales.PayloadIsUtf8())
		}, "")
		uikit.SettingsRow(locales.ContentType(), func() ui.Element {
			return uikit.Input(bound(&u.publish.message.Properties.ContentType)).Placeholder("application/json").Label(locales.MimeContentType())
		}, "")
		uikit.SettingsRow(locales.ResponseTopic(), func() ui.Element {
			return a.variableInput("mqtt-response-topic", &u.publish.message.Properties.ResponseTopic, locales.MqttResponseTopic(), collection)
		}, "")
		uikit.SettingsRow(locales.CorrelationData(), func() ui.Element {
			return uikit.Input(bound(&u.publish.message.Properties.CorrelationData)).Placeholder(locales.OpaqueReplyCorrelationValue()).Label(locales.CorrelationData())
		}, "")
		uikit.SettingsRow(locales.Expiry(), func() ui.Element {
			expiry := bound(&u.publish.expiry)
			return uikit.NumberField(bound(&u.publish.expiryText), expiry, 0, 4294967295, 1, "s",
				locales.MessageExpiryInSeconds(), "",
				func() { u.publish.message.Properties.MessageExpiry = int(expiry.Peek()) })
		}, "")
		uikit.SettingsRow(locales.TopicAlias(), func() ui.Element {
			alias := bound(&u.publish.alias)
			return uikit.NumberField(bound(&u.publish.aliasText), alias, 0, 65535, 1, "",
				locales.TopicAlias(), "",
				func() { u.publish.message.Properties.TopicAlias = int(alias.Peek()) })
		}, "")
		uikit.SettingsRowMultiline(locales.UserProperties(), func() ui.Element {
			return ui.Column().Children(func() { mqttPropertyEditor(t, &u.publish.message.Properties.UserProperties) })
		}, "")
	})
}

func (a *app) mqttWillTab(t *ui.Theme, d *requestDocument, u *mqttDocument) {
	c1 := &d.mqttConfig
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceXL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
		uikit.Checkbox(bound(&c1.Will.Enabled), locales.PublishLastWill())
		ui.Column().Disabled(see(func() bool { return !c1.Will.Enabled })).Style(style.Gap(t.Space(uikit.SpaceXL))).Children(func() {
			uikit.SettingsGroup(locales.LastWill(), func() {
				uikit.SettingsRow(locales.Topic(), func() ui.Element {
					return a.variableInput("mqtt-will-topic", &c1.Will.Topic, locales.LastWillTopic(), d.composeCollection)
				}, "")
				uikit.SettingsRowMultiline(locales.Payload(), func() ui.Element {
					return ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
							willType := bound(&u.willType)
							ui.Watch(willType.Get, func(value, before string) {
								if value != before {
									c1.Will.Type = value
									u.willPayloadEditor, u.willPayloadType = nil, ""
									changed()
								}
							})
							uikit.SelectLabels(willType, []string{"text", "json", "hex", "base64"}, optionLabel).Label(locales.WillPayloadEncoding()).Style(style.Width(uikit.WidthNarrow))
							willQoS := bound(&u.willQoS)
							ui.Watch(willQoS.Get, func(value, before string) {
								if value != before {
									c1.Will.QoS = mqttQoS(value)
									changed()
								}
							})
							uikit.Select(willQoS, []string{"0", "1", "2"}).Label(locales.WillQos()).Style(style.Width(64))
							uikit.Checkbox(bound(&c1.Will.Retain), locales.RetainMessage())
						})
						language := "text"
						if c1.Will.Type == "json" {
							language = "json"
						}
						if u.willPayloadType != language {
							u.willPayloadType, u.willPayloadEditor = language, nil
						}
						mqttPayloadEditor(&c1.Will.Payload, &u.willPayloadEditor, &u.willPayloadFor, locales.MqttLastWillPayload(), language, 140)
					})
				}, "")
			})
			if c1.Version == request.MQTT5 {
				a.mqttWillPropertiesEditor(t, d, u)
			}
		})
	})
}

func (a *app) mqttWillPropertiesEditor(t *ui.Theme, d *requestDocument, u *mqttDocument) {
	c1 := &d.mqttConfig
	uikit.SettingsGroup(locales.Mqtt50WillProperties(), func() {
		uikit.SettingsRow(locales.Delay(), func() ui.Element {
			willDelay := bound(&u.willDelay)
			return uikit.NumberField(bound(&u.willDelayText), willDelay, 0, 4294967295, 1, "s",
				locales.WillDelayInSeconds(), "",
				func() { c1.Will.Properties.WillDelay = int(willDelay.Peek()) })
		}, "")
		uikit.SettingsRow(locales.Expiry(), func() ui.Element {
			willExpiry := bound(&u.willExpiry)
			return uikit.NumberField(bound(&u.willExpiryText), willExpiry, 0, 4294967295, 1, "s",
				locales.WillMessageExpiryInSeconds(), "",
				func() { c1.Will.Properties.MessageExpiry = int(willExpiry.Peek()) })
		}, "")
		uikit.SettingsRow(locales.Format(), func() ui.Element {
			return uikit.Checkbox(bound(&c1.Will.Properties.PayloadFormat), locales.PayloadIsUtf8())
		}, "")
		uikit.SettingsRow(locales.ContentType(), func() ui.Element {
			return uikit.Input(bound(&c1.Will.Properties.ContentType)).Placeholder("application/json").Label(locales.WillMimeContentType())
		}, "")
		uikit.SettingsRow(locales.ResponseTopic(), func() ui.Element {
			return a.variableInput("mqtt-will-response", &c1.Will.Properties.ResponseTopic, locales.WillResponseTopic(), d.composeCollection)
		}, "")
		uikit.SettingsRow(locales.CorrelationData(), func() ui.Element {
			return uikit.Input(bound(&c1.Will.Properties.CorrelationData)).Placeholder(locales.OpaqueReplyCorrelationValue()).Label(locales.WillCorrelationData())
		}, "")
		uikit.SettingsRowMultiline(locales.UserProperties(), func() ui.Element {
			return ui.Column().Children(func() { mqttPropertyEditor(t, &c1.Will.Properties.UserProperties) })
		}, "")
	})
}

// mqttPropertyEditor edits ordered key/value user properties.
func mqttPropertyEditor(t *ui.Theme, props *[]request.MQTTProperty) {
	ui.DynamicOn(seeing(func() int { return len(*props) }).Get, func(count int) {
		for i := range count {
			property := &(*props)[i]
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
				uikit.Input(bound(&property.Key)).Placeholder("key").Label(locales.PropertyKey()).Style(style.Grow(1), style.MinWidth(0))
				uikit.Input(bound(&property.Value)).Placeholder("value").Label(locales.PropertyValue()).Style(style.Grow(1), style.MinWidth(0))
				uikit.RowIconButton(locales.RemoveProperty(i+1), locales.RemoveThisUserProperty(), closeIcon).OnClick(act(func() {
					*props = slices.Delete(*props, i, i+1)
				}))
			})
		}
		ui.Show(seeing(func() bool { return len(*props) < 64 }), func() {
			ui.Row().Style(style.Align(style.Center)).Children(func() {
				uikit.LinkButton(locales.AddProperty(), plusIcon).OnClick(act(func() {
					*props = append(*props, request.MQTTProperty{})
				}))
			})
		})
	})
}

// mqttResponse is the live timeline: connection events, sent and received
// messages, their properties and a bounded payload view.
func (a *app) mqttResponse(t *ui.Theme, d *requestDocument) {
	c := ui.Current()
	u := d.mqttState()
	column := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Ref(&a.editorRespPane)
	paneSize := a.editorRespPane.Size()
	column.Children(func() {
		// A row centres the title in the pane header: text given the height
		// alone is drawn from the top of its box.
		ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
			uikit.Body(locales.MqttMessages()).Style(style.SingleLine(true))
		})
		ui.Show(seeing(func() bool { return u.session != nil }), func() {
			ui.Show(see(func() bool { return u.problem != "" }), func() {
				uikit.ErrorText(see(func() string { return u.problem })).Style(style.MaxHeight(55), style.Padding(0, t.Space(uikit.SpaceL)))
			})
			ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				query := bound(&u.query)
				ui.Watch(query.Get, func(value, before string) {
					if value != before {
						changed()
					}
				})
				uikit.Input(query).Placeholder(locales.SearchTopicPayloadOrProperties()).Label(locales.SearchMqttMessages()).Style(style.Grow(1), style.MinWidth(0))
				uikit.Meta(see(func() string {
					if u.session == nil {
						return ""
					}
					snapshot := u.session.snapshot()
					return locales.RetainedPreview3(len(snapshot.events), snapshot.evicted, snapshot.dropped)
				})).Style(style.SingleLine(true))
			})
			// The timeline and the filter are read on every tick; the list is
			// made again only when what it shows changed, and the search field
			// above it keeps its focus while the person types.
			type mqttTimeline struct {
				generation int
				count      int
				evicted    int
				dropped    int
				query      string
			}
			shape := seeing(func() mqttTimeline {
				timeline := mqttTimeline{generation: int(u.fuzzyGen), query: u.query}
				if u.session != nil {
					snapshot := u.session.snapshot()
					timeline.count, timeline.evicted, timeline.dropped = len(snapshot.events), snapshot.evicted, snapshot.dropped
				}
				return timeline
			})
			ui.DynamicOn(shape.Get, func(shape mqttTimeline) {
				if u.session == nil {
					return
				}
				snapshot := u.session.snapshot()
				events, _ := filterMQTTEvents(a, u, snapshot.events, u.query)
				if len(events) == 0 {
					if strings.TrimSpace(u.query) != "" {
						uikit.EmptyState(locales.NoMatchingMqttMessages(), locales.ChangeTheSearchOrWait2(), nil)
					} else {
						uikit.EmptyState(locales.NoMqttMessagesYet(), locales.PublishOrWaitForThe(), nil)
					}
					return
				}
				if u.selected >= len(events) {
					u.selected = len(events) - 1
				}
				var selected *ui.Signal[int]
				list := func() {
					selected = ui.NewSignal(u.selected)
					ui.Watch(selected.Get, func(value, before int) {
						if value == before {
							return
						}
						u.selected = value
						changed()
					})
					uikit.DataListIndexed(len(events), func(i int) {
						e := events[i]
						direction := eventLifecycle
						switch {
						case e.failed:
							direction = eventError
						case e.direction == "In":
							direction = eventIn
						case e.direction == "Out":
							direction = eventOut
						}
						payload, fallback := "", e.name
						if e.direction == "System" {
							if e.note != "" {
								fallback += " · " + e.note
							}
						} else {
							payload = eventText(e.payload)
						}
						eventRow(direction, payload, fallback, mqttEventMeta(e), u.query)
					}).Select(selected).RowLabel(func(i int) string {
						return locales.MqttEvent(events[i].seq, events[i].name)
					}).Style(style.Grow(1))
				}
				detail := func() {
					// A selected key the list no longer has comes back as -1: the event
					// went away, and the detail says nothing is selected rather than
					// showing the oldest one left.
					settleEvent(&u.selected, len(events))
					if u.selected < 0 || u.selected >= len(events) {
						return
					}
					e := events[u.selected]
					ui.DynamicOn(seeing(func() int { return u.payloadView }).Get, func(view int) {
						key := fmt.Sprintf("%d/%d", e.seq, view)
						if u.readerKey != key {
							u.readerKey = key
							u.readerText = mqttEventText(e, view)
							u.reader = &editor.State{Buffer: editor.NewBuffer(u.readerText), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.MqttMessage()}
						}
						ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
							ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
								uikit.Meta(e.direction+" · "+e.name).Style(style.Grow(1), style.SingleLine(true))
								if e.direction != "System" {
									uikit.Tabs(bound(&u.payloadView), "MQTT payload view", locales.Text(), locales.Json(), locales.Hex()).Style(style.Width(170))
								}
								// The payload tabs keep their width beside the copy, so the
								// copy is its icon, as in the protobuf and SSE views.
								text := u.readerText
								uikit.IconButton(locales.CopyShownMessage(), locales.CopyShownMessage(), copyIcon).OnClick(act(func() {
									c.WriteClipboard(text)
								}))
							})
							ui.Show(see(func() bool { return e.properties != "" }), func() {
								uikit.DataMeta(e.properties).Style(style.TextColor(style.Palette.TextMuted), style.MaxHeight(90), style.Padding(0, t.Space(uikit.SpaceM)))
							})
							ui.Show(seeing(func() bool { return mqttEventNote(e, u.payloadView) != "" }), func() {
								// The retained cap and a non-UTF-8 fallback describe the
								// payload above it; the editor and Copy keep the bytes.
								uikit.Meta(see(func() string { return mqttEventNote(e, u.payloadView) })).Style(style.Padding(0, t.Space(uikit.SpaceM)), style.SingleLine(true))
							})
							requestCodeEditor(u.reader)
						})
					})
				}
				ui.DynamicOn(seeing(func() bool { size := paneSize.Get(); return size.Width > 0 && size.Width < 600 }).Get, func(narrow bool) {
					if narrow {
						uikit.SplitVerticalPercent(bound(&u.stackShare), list, detail).Reset(40).Style(style.Grow(1), style.MinHeight(0))
						return
					}
					uikit.Split(bound(&u.split), list, detail).Style(style.Grow(1))
				})
			})
		}, func() {
			uikit.EmptyState(locales.NoMqttConnectionYet(), locales.ConnectToPublishAndSubscribe(), nil)
		})
	})
}

// mqttPayloadEditor is the authored payload editor with a fixed height, for a
// form that scrolls instead of giving its children the remaining height.
func mqttPayloadEditor(text *string, state **editor.State, seen *string, label, language string, height float32) {
	if *state == nil || *seen != *text {
		buf := editor.NewBuffer(*text)
		if language == "json" {
			buf.SetLanguage(editor.LanguageNamed("json"))
		}
		*state = &editor.State{Buffer: buf, NoScrollPastEnd: true, SoftWrap: true, Label: label}
		*seen = *text
	}
	ui.Box().Style(style.Height(height), style.Width(style.Fill)).Children(func() { requestCodeEditor(*state) })
}

func mqttEventMeta(e mqttEvent) string {
	if e.direction == "System" {
		return fmt.Sprintf("#%d · %s", e.seq, e.at.Format("15:04:05.000"))
	}
	flags := []string{fmt.Sprintf("QoS %d", e.qos)}
	if e.retain {
		flags = append(flags, "retain")
	}
	if e.note != "" {
		flags = append(flags, e.note)
	}
	return locales.MqttEventLine(e.seq, mqttTopicLabel(e.name), e.at.Format("15:04:05.000"), strings.Join(flags, " · "), e.size)
}

// mqttTopicWidth is the most runes a meta line names of a topic before the
// levels between its start and its last one are elided.
const mqttTopicWidth = 64

// mqttTopicLabel is a topic as the meta line names it: a long topic keeps its
// start and its last level, which names what the message is about, and the
// levels between them become one ellipsis.
func mqttTopicLabel(topic string) string {
	r := []rune(topic)
	if len(r) <= mqttTopicWidth {
		return topic
	}
	slash := strings.LastIndex(topic, "/")
	if slash < 0 {
		return middleEllipsis(topic, mqttTopicWidth)
	}
	last := []rune(topic[slash+1:])
	// The slash before the last level stays, so the ellipsis reads as the
	// levels it stands for.
	keep := mqttTopicWidth - 2 - len(last)
	if keep < 1 {
		return middleEllipsis(topic, mqttTopicWidth)
	}
	return string(r[:keep]) + "…/" + string(last)
}

func mqttEventText(e mqttEvent, view int) string {
	if e.direction == "System" {
		return e.note
	}
	payload := e.payload
	text := string(payload)
	switch view {
	case 1:
		if formatted, ok := indentJSON(text); ok {
			return formatted
		}
		return text
	case 2:
		return hex.Dump(payload)
	default:
		if !utf8.Valid(payload) {
			return hex.Dump(payload)
		}
		return text
	}
}

// mqttEventNote is what the payload view cannot carry: a body cut by the
// retained cap, or bytes shown as hex because they are not UTF-8. It belongs
// above the editor, not in the text Copy takes.
func mqttEventNote(e mqttEvent, view int) string {
	if e.direction == "System" {
		return ""
	}
	var notes []string
	if view != 2 && !utf8.Valid(e.payload) {
		notes = append(notes, locales.NotUtf8ShownAsHex())
	}
	if len(e.payload) < e.size {
		notes = append(notes, strings.TrimSpace(locales.RetainedOfBytes(len(e.payload), e.size)))
	}
	return strings.Join(notes, " · ")
}

func (a *app) drainMQTT() {
	for _, d := range a.documents {
		u := d.mqttUI
		if d.protocol == "MQTT" && u != nil && u.session != nil && u.session.snapshot().finished {
			d.composeWaiting, d.sendCancel, d.sendCancelling = false, nil, false
		}
	}
}

func (a *app) connectMQTT(d *requestDocument) {
	u := d.mqttState()
	if u.session != nil && !u.session.snapshot().finished {
		return
	}
	// The last will's payload editor owns the text while its tab shows it.
	if u.willPayloadEditor != nil {
		d.mqttConfig.Will.Payload = u.willPayloadEditor.Buffer.String()
	}
	r := d.value().Request
	// Saved publish drafts are validated when they are sent, not when the
	// broker connection opens.
	r.MQTT.Messages = nil
	// 3.1.1 needs a client ID, but the generated one belongs to this
	// connection only; the saved document keeps its empty field. A persistent
	// 3.1.1 session must use an explicit ID, so leave that to Validate.
	if r.MQTT.Version == request.MQTT311 && r.MQTT.ClientID == "" && r.MQTT.CleanStartEnabled() {
		r.MQTT.ClientID = newMQTTClientID()
	}
	in, vars := a.sendContext(r), a.activeVars()
	prepared, cfg, err := r.PrepareMQTT(in, vars)
	if err != nil {
		u.problem = err.Error()
		return
	}
	address, secure, err := request.MQTTEndpoint(prepared.URL)
	if err != nil {
		u.problem = err.Error()
		return
	}
	websocket := strings.HasPrefix(strings.ToLower(prepared.URL), "ws://") ||
		strings.HasPrefix(strings.ToLower(prepared.URL), "wss://")
	// A WebSocket upgrade is HTTP, so it follows the running capture proxy
	// like gRPC; raw MQTT TCP connects directly. Evaluate both on every dial,
	// so a reconnect follows the proxy's current state.
	proxy := func() (string, []byte) {
		if !websocket || a.srv == nil || !a.srv.Running() {
			return "", nil
		}
		return a.srv.Addr(), a.srv.CACertificate()
	}
	verify := in.InheritSettings(r.Settings).Verifies()
	tlsConfig := func(proxyCA []byte) (*tls.Config, error) {
		if !secure {
			return nil, nil
		}
		// Read the certificate files for every connect and reconnect, as the
		// other protocol clients do. proxyCA trusts the capture proxy's
		// interception certificate for wss.
		return in.Certificates.TLSConfig(address, proxyCA, !verify)
	}
	u.session = openMQTTSession(prepared.URL, r, in, vars, cfg, proxy, verify, tlsConfig, a.invalidate)
	u.fuzzyGen++
	u.problem, u.query, u.readerKey, u.reader, u.selected = "", "", "", nil, 0
	d.composeWaiting, d.sendCancel, d.sendCancelling = true, u.session.cancel, false
	d.historyPick, d.comparing = 0, false
}

func (a *app) publishMQTT(d *requestDocument) {
	u := d.mqttState()
	s := u.session
	if s == nil {
		return
	}
	r := s.input
	r.MQTT.Messages = []request.MQTTMessage{u.draftMessage()}
	r.MQTT.Topics = nil
	_, cfg, err := r.PrepareMQTT(s.scope, s.vars)
	if err != nil {
		u.problem = err.Error()
		return
	}
	if len(cfg.Messages) != 1 {
		return
	}
	m := cfg.Messages[0]
	payload, err := request.MQTTPayload(m.Payload, m.Type)
	if err != nil {
		u.problem = err.Error()
		return
	}
	u.problem = ""
	s.publish(request.MQTTPublish{Topic: m.Topic, Payload: payload, QoS: m.QoS, Retain: m.Retain, Properties: m.Properties},
		cmp.Or(m.Name, m.Topic))
}

func (a *app) subscribeMQTT(d *requestDocument) {
	u := d.mqttState()
	s := u.session
	if s == nil {
		return
	}
	r := s.input
	r.MQTT.Topics = d.mqttConfig.Topics
	_, cfg, err := r.PrepareMQTT(s.scope, s.vars)
	if err != nil {
		u.problem = err.Error()
		return
	}
	subs := cfg.TopicsToSubscribe()
	if len(subs) == 0 {
		u.problem = locales.MqttNeedsTopic()
		return
	}
	u.problem = ""
	s.subscribe(subs)
}

func (a *app) unsubscribeMQTT(d *requestDocument) {
	if u := d.mqttUI; u != nil && u.session != nil {
		u.session.unsubscribeAll()
	}
}

func (a *app) mqttActions(d *requestDocument, editing bool) []action {
	ready := editing && d.protocol == "MQTT"
	var u *mqttDocument
	var s mqttSnapshot
	if ready {
		u = d.mqttState()
		s = u.session.snapshot()
	}
	live := ready && s.ready && !s.busy && !d.sendCancelling
	return []action{
		do("request.mqtt-publish", locales.PublishMqttMessage(), func() { a.publishMQTT(d) }).when(live, locales.ConnectMqttFirst()),
		do("request.mqtt-subscribe", locales.SubscribeMqttTopics(), func() { a.subscribeMQTT(d) }).when(live, locales.ConnectMqttFirst()),
		do("request.mqtt-unsubscribe", locales.UnsubscribeMqttTopics(), func() { a.unsubscribeMQTT(d) }).when(live && len(s.subscriptions) > 0, locales.NoActiveMqttSubscriptions()),
	}
}
