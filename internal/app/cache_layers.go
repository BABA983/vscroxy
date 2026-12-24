package app

import (
	"cmp"
	"strconv"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/dunglas/httpsfv"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type cacheLayer struct {
	result, reason string
	ttl            int64
	hasTTL         bool
}

// RFC 9211 orders members from the origin side towards the client. Keep that
// order even if a member has no recognizable outcome. Ignore opaque keys and details.
func parseCacheLayers(values []string) []cacheLayer {
	list, err := httpsfv.UnmarshalList(values)
	if err != nil {
		return nil
	}
	var layers []cacheLayer
	for _, member := range list {
		item, ok := member.(httpsfv.Item)
		if !ok {
			return nil
		}
		switch item.Value.(type) {
		case httpsfv.Token, string:
		default:
			return nil
		}
		var layer cacheLayer
		hit, hasHit := item.Params.Get("hit")
		fwd, hasFwd := item.Params.Get("fwd")
		if hit == true && !hasFwd {
			layer.result = "HIT"
		}
		if token, ok := fwd.(httpsfv.Token); ok && !hasHit {
			layer.result = "FWD"
			switch token {
			case "bypass", "method", "uri-miss", "vary-miss", "miss", "request", "stale", "partial":
				layer.reason = string(token)
			}
		}
		ttl, _ := item.Params.Get("ttl")
		layer.ttl, layer.hasTTL = ttl.(int64)
		layers = append(layers, layer)
	}
	return layers
}

func cacheLayerSummary(layers []cacheLayer) (string, string) {
	if len(layers) > 1 {
		return locales.CacheChain(), locales.CacheChainOrder()
	}
	if len(layers) == 1 {
		switch layers[0].result {
		case "HIT":
			return "HIT", locales.FieldHit()
		case "FWD":
			return "FWD", locales.CacheForwarded()
		}
	}
	return locales.CacheUnclear(), locales.CacheMultiple()
}

func (layer cacheLayer) publicEntry() string {
	entry := "…"
	switch layer.result {
	case "HIT":
		entry += "; hit"
	case "FWD":
		entry += "; fwd=" + cmp.Or(layer.reason, "…")
	}
	if layer.hasTTL {
		entry += "; ttl=" + strconv.FormatInt(layer.ttl, 10)
	}
	return entry
}

func (links *fieldLinks) cacheLayerView(t *ui.Theme, layers []cacheLayer) {
	// Compare reported seconds on one scale, not percentages of unknown lifetimes.
	count := min(16, len(layers))
	var longest int64
	for _, layer := range layers[:count] {
		longest = max(longest, layer.ttl)
	}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		for i, layer := range layers {
			if i == count {
				uikit.Meta(locales.CacheLayerLimit()).Style(s.Width(s.Fill))
				break
			}
			color := s.Palette.TextMuted
			caption := ""
			switch layer.result {
			case "HIT":
				color = s.Palette.Success
				caption = locales.CacheLayerHit()
			case "FWD":
				color = s.Palette.Warning
				caption = locales.CacheLayerForward()
				switch layer.reason {
				case "miss":
					caption = locales.CacheLayerMiss()
				case "stale":
					caption = locales.CacheLayerStale()
				}
				if layer.reason != "" {
					caption = layer.reason + " · " + caption
				}
			default:
				layer.result = locales.Unknown()
			}
			label := locales.CacheLayerIndex(strconv.Itoa(i + 1))
			insightStop(t, i, count, false, color, func() {
				field := links.fields("", "Cache-Status")
				field.index = i
				field.value = layer.publicEntry()
				links.row(t, label, field, func() {
					uikit.Badge(layer.result, color)
					uikit.Tip(uikit.Small(caption).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")), caption)
					if layer.hasTTL {
						ttl := "TTL  " + strconv.FormatInt(layer.ttl, 10) + " s"
						ui.Column().Style(s.Width(s.Percent(30)), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
							uikit.Tip(uikit.Meta(ttl).Style(s.FontFeatures("tnum"), s.SingleLine(true), s.Ellipsis("…")), ttl)
							if longest > 0 {
								ui.Box().Style(s.Width(s.Fill), s.Height(t.Space(uikit.SpaceXS)), s.Background(s.Palette.Border), s.Radius(uikit.RadiusInner)).Children(func() {
									if layer.ttl > 0 {
										ui.Box().Style(s.Width(s.Percent(100*float32(layer.ttl)/float32(longest))), s.Height(s.Fill), s.Background(color), s.Radius(uikit.RadiusInner))
									}
								})
							}
						})
					}
				}, func() {
					_, note := cacheLayerSummary([]cacheLayer{layer})
					uikit.Small(note).Style(s.Width(s.Fill))
					if layer.hasTTL {
						uikit.Small(locales.CacheLayerTtl()).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
					}
				})
			})
		}
	})
}
