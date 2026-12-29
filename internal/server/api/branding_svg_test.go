package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"gpuworks.ai/gpuworks/internal/server/store"
)

const svgNS = `xmlns="http://www.w3.org/2000/svg"`

func TestCheckSVGAcceptsDesignToolExports(t *testing.T) {
	for name, svg := range map[string]string{
		"plain":  `<svg ` + svgNS + `><rect width="1" height="1"/></svg>`,
		"figma":  "\ufeff" + `<svg width="8" height="8" viewBox="0 0 8 8" fill="none" ` + svgNS + `><g clip-path="url(#a)"><path d="M0 0h8v8H0z" fill="#0060D2"/></g><defs><clipPath id="a"><rect width="8" height="8"/></clipPath></defs></svg>`,
		"sketch": `<?xml version="1.0" encoding="UTF-8"?><svg ` + svgNS + ` xmlns:xlink="http://www.w3.org/1999/xlink"><title>标志 on</title><use xlink:href="#p"/><!-- <script> in a comment --></svg>`,
		"illustrator": `<?xml version="1.0" encoding="iso-8859-1"?><!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd" [
	<!ENTITY ns_svg "http://www.w3.org/2000/svg">
	<!ENTITY ns_xlink 'http://www.w3.org/1999/xlink'>
]><svg xmlns="&ns_svg;" xmlns:xlink="&ns_xlink;"><style type="text/css"><![CDATA[.a{fill:#fff}]]></style><path class="a" d="M0 0"/></svg>`,
		"inkscape": `<svg:svg xmlns:svg="http://www.w3.org/2000/svg" xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" inkscape:onion="1"><svg:g/></svg:svg>`,
	} {
		if err := checkSVG([]byte(svg)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckSVGRefusals(t *testing.T) {
	for name, tc := range map[string]struct{ svg, found string }{
		"script":              {`<svg ` + svgNS + `><script>alert(1)</script></svg>`, "<script>"},
		"nested script":       {`<svg ` + svgNS + `><g><g><script href="x"/></g></g></svg>`, "<script>"},
		"prefixed script":     {`<svg ` + svgNS + ` xmlns:h="http://www.w3.org/1999/xhtml"><h:script/></svg>`, "<script>"},
		"foreignObject":       {`<svg ` + svgNS + `><foreignObject/></svg>`, "<foreignObject>"},
		"handler on the root": {`<svg ` + svgNS + ` onload="alert(1)"/>`, "onload"},
		"handler inside":      {`<svg ` + svgNS + `><a onClick='x'/></svg>`, "onClick"},
		"markup in an entity": {`<!DOCTYPE svg [<!ENTITY x "<script>alert(1)</script>">]><svg ` + svgNS + `>&x;</svg>`, "<!ENTITY>"},
		"escaped entity":      {`<!DOCTYPE svg [<!ENTITY x "&#60;script/>">]><svg ` + svgNS + `>&x;</svg>`, "<!ENTITY>"},
		"parameter entity":    {`<!DOCTYPE svg [<!ENTITY % x SYSTEM "http://example.com/x">]><svg ` + svgNS + `/>`, "<!ENTITY>"},
		"not XML":             {`\x89PNG`, ""},
		"unclosed":            {`<svg ` + svgNS + `><g></svg>`, ""},
		"truncated":           {`<svg ` + svgNS + `><g>`, ""},
		"unknown entity":      {`<svg ` + svgNS + `>&nope;</svg>`, ""},
		"html":                {`<html><svg ` + svgNS + `/></html>`, ""},
		"two roots":           {`<svg ` + svgNS + `/><svg ` + svgNS + `/>`, ""},
		"only a comment":      {`<!-- nothing -->`, ""},
	} {
		err := checkSVG([]byte(tc.svg))
		var unsafe *svgUnsafeError
		if tc.found == "" {
			if !errors.Is(err, errSVGInvalid) {
				t.Errorf("%s = %v, want an unreadable document", name, err)
			}
		} else if !errors.As(err, &unsafe) || unsafe.found != tc.found {
			t.Errorf("%s = %v, want a refusal of %s", name, err, tc.found)
		}
	}
}

// A refused SVG changes nothing and says why; one stored before the check
// stays readable and may be sent back with other edits.
func TestBrandingSVGUpload(t *testing.T) {
	st, memory := auditedStore(t)
	rig := newTokenRigOn(t, st)
	const path = "/api/v1/branding"
	dataURL := func(svg string) string {
		return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
	}
	old := store.Branding{Logo: dataURL(`<svg onload="x"/>`), LogoDark: dataURL("not xml")}
	if err := st.SetBranding(old); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"logo", "logo_dark"} {
		for svg, want := range map[string]string{
			`<svg ` + svgNS + `><script/></svg>`: `"code":"BRANDING_SVG_UNSAFE","error":"` + field + `: an SVG logo cannot contain <script>","params":{"field":"` + field + `","found":"<script>"}`,
			`<svg`:                               `"code":"BRANDING_SVG_INVALID"`,
		} {
			rec := rig.do(rig.session, http.MethodPatch, path, `{"product_name":"Uncommitted","`+field+`":"`+dataURL(svg)+`"}`)
			// The encoder escapes < and >.
			body := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(rec.Body.String())
			if rec.Code != http.StatusBadRequest || !strings.Contains(body, want) || !strings.Contains(body, `"field":"`+field+`"`) {
				t.Errorf("PATCH %s %s = %d %s", field, svg, rec.Code, body)
			}
		}
	}
	if st.Branding() != old || len(memory.Events()) != 0 {
		t.Fatal("a refused SVG changed the branding or the audit log")
	}
	var sent map[string]string
	if err := json.Unmarshal(rig.do("", http.MethodGet, path, "").Body.Bytes(), &sent); err != nil {
		t.Fatal(err)
	}
	sent["product_name"] = "Acme"
	raw, _ := json.Marshal(sent)
	want := old
	want.ProductName = "Acme"
	if rec := rig.do(rig.session, http.MethodPatch, path, string(raw)); rec.Code != http.StatusOK || st.Branding() != want {
		t.Fatalf("resending stored logos = %d", rec.Code)
	}
}
