package inspect

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/locales"
)

func BrowserPolicies(target string, res http.Header) HTTPTopic {
	var topic HTTPTopic
	for _, p := range []struct{ name, label string }{
		{"Content-Security-Policy", "CSP"}, {"Content-Security-Policy-Report-Only", "CSP · Report-Only"},
		{"Strict-Transport-Security", "HSTS"}, {"Referrer-Policy", "Referrer-Policy"}, {"Permissions-Policy", "Permissions-Policy"},
		{"X-Frame-Options", "XFO"}, {"Cross-Origin-Opener-Policy", "COOP"}, {"Cross-Origin-Embedder-Policy", "COEP"}, {"Cross-Origin-Resource-Policy", "CORP"},
	} {
		values := res.Values(p.name)
		if len(values) == 0 {
			continue
		}
		detail := policyEffect(target, p.name, strings.TrimSpace(strings.Join(values, ", ")))
		topic.Rules = append(topic.Rules, HTTPRule{Response: p.name, Label: p.label, Detail: detail})
	}
	if len(topic.Rules) > 0 {
		topic.Summary = strconv.Itoa(len(topic.Rules)) + " · " + locales.PolicyFields()
		topic.Note = locales.PolicyContext()
	}
	return topic
}

func policyEffect(target, name, value string) string {
	switch name {
	case "Content-Security-Policy":
		return locales.PolicyCsp()
	case "Content-Security-Policy-Report-Only":
		return locales.HttpFieldContentSecurityPolicyReportOnly()
	case "Strict-Transport-Security":
		u, err := url.Parse(target)
		if err != nil || u.Hostname() == "" {
			break
		}
		if u.Scheme == "http" {
			return locales.PolicyPlain()
		}
		if u.Scheme != "https" {
			break
		}
		var found bool
		var age uint64
		for directive := range strings.SplitSeq(value, ";") {
			key, v, _ := strings.Cut(strings.TrimSpace(directive), "=")
			if strings.EqualFold(strings.TrimSpace(key), "max-age") {
				age, err = strconv.ParseUint(strings.TrimSpace(v), 10, 64)
				if err != nil || found {
					return locales.PolicyUnclear()
				}
				found = true
			}
		}
		if !found {
			break
		}
		if age == 0 {
			return locales.PolicyForget()
		}
		return locales.PolicyUpgrade()
	case "Referrer-Policy":
		var effect string
		for token := range strings.SplitSeq(value, ",") {
			switch strings.ToLower(strings.TrimSpace(token)) {
			case "no-referrer":
				effect = locales.PolicyNoRef()
			case "strict-origin-when-cross-origin":
				effect = locales.PolicyStrictRef()
			case "origin":
				effect = locales.PolicyRefOrigin()
			case "same-origin":
				effect = locales.PolicyRefSame()
			case "strict-origin":
				effect = locales.PolicyRefStrictOrigin()
			case "origin-when-cross-origin":
				effect = locales.PolicyRefCross()
			case "unsafe-url":
				effect = locales.PolicyRefUrl()
			case "no-referrer-when-downgrade":
				effect = locales.PolicyRefDowngrade()
			}
		}
		if effect != "" {
			return effect
		}
	case "Permissions-Policy":
		return locales.PolicyFeatures()
	case "X-Frame-Options":
		switch strings.ToUpper(value) {
		case "DENY":
			return locales.PolicyDeny()
		case "SAMEORIGIN":
			return locales.PolicyFrame()
		}
	case "Cross-Origin-Opener-Policy":
		token, _, _ := strings.Cut(value, ";")
		switch token {
		case "same-origin":
			return locales.PolicyOpener()
		case "same-origin-allow-popups":
			return locales.PolicyPopups()
		case "unsafe-none":
			return locales.PolicyLoose()
		}
	case "Cross-Origin-Embedder-Policy":
		token, _, _ := strings.Cut(value, ";")
		switch token {
		case "require-corp":
			return locales.PolicyEmbed()
		case "credentialless":
			return locales.PolicyAnonymous()
		case "unsafe-none":
			return locales.PolicyLoose()
		}
	case "Cross-Origin-Resource-Policy":
		switch value {
		case "same-origin":
			return locales.PolicyOrigin()
		case "same-site":
			return locales.PolicySite()
		case "cross-origin":
			return locales.PolicyCross()
		}
	}
	return locales.PolicyUnclear()
}
