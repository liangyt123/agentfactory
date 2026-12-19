package videoingest

import (
	"encoding/hex"
	"errors"
	"html"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LicensedPhoto is a host-rebuilt render projection. It neither proves spoken
// facts nor gives a model permission to source/relicense or use arbitrary photos.
type LicensedPhoto struct {
	Subject     string `json:"subject"`
	Page        string `json:"page"`
	Creator     string `json:"creator"`
	License     string `json:"license"`
	Changes     string `json:"changes"`
	OriginalSHA string `json:"original_sha256"`
	IntakeSHA   string `json:"reviewed_intake_sha256,omitempty"`
}

func (p LicensedPhoto) Validate() error {
	u, e := url.Parse(p.Page)
	sha, he := hex.DecodeString(p.OriginalSHA)
	bounded := func(s string, n int) bool {
		return strings.TrimSpace(s) == s && s != "" && utf8.RuneCountInString(s) <= n && !strings.ContainsAny(s, "<>") && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
	}
	if !bounded(p.Subject, 22) || !bounded(p.Creator, 48) || !bounded(p.Page, 512) || e != nil || u.Scheme != "https" || u.Host != "commons.wikimedia.org" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		!strings.HasPrefix(u.Path, "/wiki/File:") || len(u.Path) == len("/wiki/File:") || len(sha) != 32 || he != nil || strings.ToLower(p.OriginalSHA) != p.OriginalSHA {
		return errors.New("expected exact original digest, reviewed subject, creator and Commons file page")
	}
	if p.IntakeSHA != "" {
		b, e := hex.DecodeString(p.IntakeSHA)
		if e != nil || len(b) != 32 || strings.ToLower(p.IntakeSHA) != p.IntakeSHA || p.IntakeSHA == p.OriginalSHA || p.Changes == "original" {
			return errors.New("invalid separately reviewed intake derivative")
		}
	}
	switch p.License {
	case "Public domain", "CC0", "CC BY 4.0":
	default:
		return errors.New("unsupported or missing approved photo license")
	}
	switch p.Changes {
	case "original", "resized", "cropped", "resized_and_cropped":
	default:
		return errors.New("photo needs explicit original/derivative disclosure")
	}
	return nil
}

// Reuses the ordinary image clip and timing; the source credit is static and
// cannot be rewritten by the storyboard. No online assets are loaded.
func (p LicensedPhoto) credit() string { return p.renderCredit(false) }

func (p LicensedPhoto) renderCredit(matte bool) string {
	change := map[string]string{"original": "原图", "resized": "缩放", "cropped": "裁切", "resized_and_cropped": "缩放、裁切"}[p.Changes]
	license := html.EscapeString(p.License)
	if p.License == "CC BY 4.0" {
		license = `<a href="https://creativecommons.org/licenses/by/4.0/" style="color:inherit">CC BY 4.0</a>`
	}
	style := "top:100%;background:#101722"
	if matte {
		style = "top:calc(100% + 46px);background:transparent"
		change += "、隐去背景（主体未修改）"
	}
	return `<div data-licensed-visual-example="true" style="position:absolute;left:0;right:0;` + style + `;color:#fff;font:20px/1.2 sans-serif;padding:5px 10px;box-sizing:border-box"><span>实物示例 · 非交易或供货证据</span><br><span data-photo-credit="true"><a style="color:inherit" href="` + html.EscapeString(p.Page) + `">` + html.EscapeString(p.Creator) + ` / Wikimedia Commons</a> · ` + license + ` · ` + change + `</span></div>`
}
