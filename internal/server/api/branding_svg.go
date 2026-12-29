package api

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"golang.org/x/net/html/charset"
)

var errSVGInvalid = errors.New("not a readable SVG document")

// svgUnsafeError names what in an SVG could run or embed a page.
type svgUnsafeError struct{ found string }

func (e *svgUnsafeError) Error() string {
	return "an SVG logo cannot contain " + e.found
}

var (
	svgEntityDecl = regexp.MustCompile(`<!ENTITY\s`)
	// Illustrator declares its namespaces this way: <!ENTITY ns_svg "http://…">.
	svgPlainEntity = regexp.MustCompile(`<!ENTITY\s+([\w.:-]+)\s+(?:"([^"<&%]*)"|'([^'<&%]*)')\s*>`)
)

// checkSVG accepts a well-formed document whose root is svg and that has no
// script, no foreignObject and no event handler attribute.
func checkSVG(raw []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.CharsetReader = charset.NewReaderLabel
	depth, roots := 0, 0
	for {
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: %v", errSVGInvalid, err)
		}
		switch t := token.(type) {
		case xml.Directive:
			entities, err := svgEntities("<!" + string(t) + ">")
			if err != nil {
				return err
			}
			dec.Entity = entities
		case xml.StartElement:
			if depth == 0 {
				roots++
				if roots > 1 || t.Name.Local != "svg" {
					return fmt.Errorf("%w: the root element is not a single svg", errSVGInvalid)
				}
			}
			depth++
			for _, name := range []string{"script", "foreignObject"} {
				if strings.EqualFold(t.Name.Local, name) {
					return &svgUnsafeError{found: "<" + name + ">"}
				}
			}
			for _, attr := range t.Attr {
				if attr.Name.Space == "" && len(attr.Name.Local) > 2 && strings.EqualFold(attr.Name.Local[:2], "on") {
					return &svgUnsafeError{found: attr.Name.Local}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	if roots == 0 {
		return fmt.Errorf("%w: it has no svg element", errSVGInvalid)
	}
	return nil
}

// svgEntities reads the entities a DOCTYPE declares. Only plain text is
// allowed: a browser parses an entity's value as markup, so one with a tag or
// a reference in it could bring in an element this check never sees.
func svgEntities(doctype string) (map[string]string, error) {
	plain := svgPlainEntity.FindAllStringSubmatch(doctype, -1)
	if len(plain) != len(svgEntityDecl.FindAllString(doctype, -1)) {
		return nil, &svgUnsafeError{found: "<!ENTITY>"}
	}
	entities := make(map[string]string, len(plain))
	for _, m := range plain {
		entities[m[1]] = m[2] + m[3]
	}
	return entities, nil
}
