package main

import (
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"

	"blr-drive-time-map/core/query"
)

// This file provides the small JSON reader/writer used by the wasm entrypoint.
// It deliberately avoids encoding/json: linking encoding/json (and reflect)
// pushed core.wasm over the 3 MB T09 gate. The host commands still use
// core/model.Load and encoding/json for full validation.

type jsonParser struct {
	data []byte
	i    int
}

func (p *jsonParser) fail(msg string) error {
	return fmt.Errorf("json at byte %d: %s", p.i, msg)
}

func (p *jsonParser) skipWS() {
	for p.i < len(p.data) {
		switch p.data[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func (p *jsonParser) parseHex4() (rune, error) {
	if p.i+4 > len(p.data) {
		return 0, p.fail("short \\u escape")
	}
	var v rune
	for k := 0; k < 4; k++ {
		c := p.data[p.i+k]
		var d rune
		switch {
		case c >= '0' && c <= '9':
			d = rune(c - '0')
		case c >= 'a' && c <= 'f':
			d = rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = rune(c-'A') + 10
		default:
			return 0, p.fail("invalid \\u escape")
		}
		v = v*16 + d
	}
	p.i += 4
	return v, nil
}

func (p *jsonParser) parseString() (string, error) {
	p.skipWS()
	if p.i >= len(p.data) || p.data[p.i] != '"' {
		return "", p.fail("expected string")
	}
	p.i++
	out := make([]byte, 0, 32)
	for p.i < len(p.data) {
		c := p.data[p.i]
		if c == '"' {
			p.i++
			return string(out), nil
		}
		if c == '\\' {
			p.i++
			if p.i >= len(p.data) {
				return "", p.fail("unterminated escape")
			}
			esc := p.data[p.i]
			p.i++
			switch esc {
			case '"', '\\', '/':
				out = append(out, esc)
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'u':
				r, err := p.parseHex4()
				if err != nil {
					return "", err
				}
				if r >= 0xD800 && r <= 0xDBFF {
					// Combine a valid UTF-16 surrogate pair; lone surrogates
					// become U+FFFD, matching encoding/json.
					if p.i+6 <= len(p.data) && p.data[p.i] == '\\' && p.data[p.i+1] == 'u' {
						save := p.i
						p.i += 2
						lo, err2 := p.parseHex4()
						if err2 == nil && lo >= 0xDC00 && lo <= 0xDFFF {
							r = 0x10000 + (r-0xD800)<<10 + (lo - 0xDC00)
						} else {
							p.i = save
							r = utf8.RuneError
						}
					} else {
						r = utf8.RuneError
					}
				} else if r >= 0xDC00 && r <= 0xDFFF {
					r = utf8.RuneError
				}
				out = utf8.AppendRune(out, r)
			default:
				return "", p.fail("invalid escape")
			}
			continue
		}
		if c < 0x20 {
			return "", p.fail("control character in string")
		}
		out = append(out, c)
		p.i++
	}
	return "", p.fail("unterminated string")
}

func (p *jsonParser) skipString() error {
	p.skipWS()
	if p.i >= len(p.data) || p.data[p.i] != '"' {
		return p.fail("expected string")
	}
	p.i++
	for p.i < len(p.data) {
		c := p.data[p.i]
		if c == '"' {
			p.i++
			return nil
		}
		if c == '\\' {
			p.i++
			if p.i >= len(p.data) {
				return p.fail("unterminated escape")
			}
			esc := p.data[p.i]
			p.i++
			switch esc {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
			case 'u':
				if _, err := p.parseHex4(); err != nil {
					return err
				}
			default:
				return p.fail("invalid escape")
			}
			continue
		}
		if c < 0x20 {
			return p.fail("control character in string")
		}
		p.i++
	}
	return p.fail("unterminated string")
}

// scanNumber consumes a valid JSON number starting at p.i.
func (p *jsonParser) scanNumber() error {
	if p.i < len(p.data) && p.data[p.i] == '-' {
		p.i++
	}
	if p.i >= len(p.data) {
		return p.fail("invalid number")
	}
	switch {
	case p.data[p.i] == '0':
		p.i++
	case p.data[p.i] >= '1' && p.data[p.i] <= '9':
		for p.i < len(p.data) && isDigit(p.data[p.i]) {
			p.i++
		}
	default:
		return p.fail("invalid number")
	}
	if p.i < len(p.data) && p.data[p.i] == '.' {
		p.i++
		if p.i >= len(p.data) || !isDigit(p.data[p.i]) {
			return p.fail("invalid number")
		}
		for p.i < len(p.data) && isDigit(p.data[p.i]) {
			p.i++
		}
	}
	if p.i < len(p.data) && (p.data[p.i] == 'e' || p.data[p.i] == 'E') {
		p.i++
		if p.i < len(p.data) && (p.data[p.i] == '+' || p.data[p.i] == '-') {
			p.i++
		}
		if p.i >= len(p.data) || !isDigit(p.data[p.i]) {
			return p.fail("invalid number")
		}
		for p.i < len(p.data) && isDigit(p.data[p.i]) {
			p.i++
		}
	}
	return nil
}

func (p *jsonParser) parseNumber() (float64, error) {
	p.skipWS()
	start := p.i
	if err := p.scanNumber(); err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(string(p.data[start:p.i]), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, p.fail("number out of range")
	}
	return v, nil
}

func (p *jsonParser) expect(c byte) error {
	p.skipWS()
	if p.i >= len(p.data) || p.data[p.i] != c {
		return p.fail(fmt.Sprintf("expected %q", string(c)))
	}
	p.i++
	return nil
}

func (p *jsonParser) expectLiteral(lit string) error {
	if p.i+len(lit) > len(p.data) || string(p.data[p.i:p.i+len(lit)]) != lit {
		return p.fail("invalid literal")
	}
	p.i += len(lit)
	return nil
}

func (p *jsonParser) skipValue() error {
	p.skipWS()
	if p.i >= len(p.data) {
		return p.fail("unexpected end of input")
	}
	switch c := p.data[p.i]; c {
	case '"':
		return p.skipString()
	case '{':
		p.i++
		p.skipWS()
		if p.i < len(p.data) && p.data[p.i] == '}' {
			p.i++
			return nil
		}
		for {
			if err := p.skipString(); err != nil {
				return err
			}
			if err := p.expect(':'); err != nil {
				return err
			}
			if err := p.skipValue(); err != nil {
				return err
			}
			p.skipWS()
			if p.i >= len(p.data) {
				return p.fail("unterminated object")
			}
			ch := p.data[p.i]
			p.i++
			if ch == '}' {
				return nil
			}
			if ch != ',' {
				return p.fail("expected , or }")
			}
		}
	case '[':
		p.i++
		p.skipWS()
		if p.i < len(p.data) && p.data[p.i] == ']' {
			p.i++
			return nil
		}
		for {
			if err := p.skipValue(); err != nil {
				return err
			}
			p.skipWS()
			if p.i >= len(p.data) {
				return p.fail("unterminated array")
			}
			ch := p.data[p.i]
			p.i++
			if ch == ']' {
				return nil
			}
			if ch != ',' {
				return p.fail("expected , or ]")
			}
		}
	case 't':
		return p.expectLiteral("true")
	case 'f':
		return p.expectLiteral("false")
	case 'n':
		return p.expectLiteral("null")
	default:
		if c == '-' || isDigit(c) {
			return p.scanNumber()
		}
		return p.fail("unexpected character")
	}
}

func (p *jsonParser) finish() error {
	p.skipWS()
	if p.i != len(p.data) {
		return p.fail("trailing data")
	}
	return nil
}

// parseModelRates extracts and validates the all-day routing parameters from
// model.json. It mirrors the all-day checks of core/model.Model.Validate.
func parseModelRates(data []byte) (query.RateTable, error) {
	p := jsonParser{data: data}
	rt := query.RateTable{Classes: map[string]float64{}}
	var version, junctionS float64
	var method, defaultClass string
	hasAllDay := false

	if err := p.expect('{'); err != nil {
		return rt, fmt.Errorf("model: %w", err)
	}
	p.skipWS()
	if p.i < len(p.data) && p.data[p.i] == '}' {
		p.i++
	} else {
		for {
			key, err := p.parseString()
			if err != nil {
				return rt, fmt.Errorf("model: %w", err)
			}
			if err := p.expect(':'); err != nil {
				return rt, fmt.Errorf("model: %w", err)
			}
			switch key {
			case "version":
				v, err := p.parseNumber()
				if err != nil {
					return rt, fmt.Errorf("model: %w", err)
				}
				version = v
			case "method":
				s, err := p.parseString()
				if err != nil {
					return rt, fmt.Errorf("model: %w", err)
				}
				method = s
			case "all_day":
				if err := p.parseAllDay(&rt); err != nil {
					return rt, fmt.Errorf("model: %w", err)
				}
				junctionS = rt.JunctionS
				defaultClass = rt.DefaultClass
				hasAllDay = true
			default:
				if err := p.skipValue(); err != nil {
					return rt, fmt.Errorf("model: %w", err)
				}
			}
			p.skipWS()
			if p.i >= len(p.data) {
				return rt, fmt.Errorf("model: unexpected end of input")
			}
			ch := p.data[p.i]
			p.i++
			if ch == '}' {
				break
			}
			if ch != ',' {
				return rt, fmt.Errorf("model: %w", p.fail("expected , or }"))
			}
		}
	}
	if err := p.finish(); err != nil {
		return rt, fmt.Errorf("model: %w", err)
	}

	if version != 1 {
		return rt, fmt.Errorf("model: unsupported version %v", version)
	}
	if method == "" {
		return rt, fmt.Errorf("model: missing method")
	}
	if !hasAllDay {
		return rt, fmt.Errorf("model: missing all_day")
	}
	rt.JunctionS = junctionS
	rt.DefaultClass = defaultClass
	if defaultClass == "" {
		return rt, fmt.Errorf("model: missing all_day.default_class")
	}
	if math.IsNaN(rt.JunctionS) || math.IsInf(rt.JunctionS, 0) || rt.JunctionS <= 0 {
		return rt, fmt.Errorf("model: invalid all_day.junction_s")
	}
	if len(rt.Classes) == 0 {
		return rt, fmt.Errorf("model: all_day.classes is empty")
	}
	for name, rate := range rt.Classes {
		if math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 {
			return rt, fmt.Errorf("model: class %q has invalid sec_per_m", name)
		}
	}
	return rt, nil
}

func (p *jsonParser) parseAllDay(rt *query.RateTable) error {
	if err := p.expect('{'); err != nil {
		return err
	}
	p.skipWS()
	if p.i < len(p.data) && p.data[p.i] == '}' {
		p.i++
		return nil
	}
	for {
		key, err := p.parseString()
		if err != nil {
			return err
		}
		if err := p.expect(':'); err != nil {
			return err
		}
		switch key {
		case "junction_s":
			v, err := p.parseNumber()
			if err != nil {
				return err
			}
			rt.JunctionS = v
		case "default_class":
			s, err := p.parseString()
			if err != nil {
				return err
			}
			rt.DefaultClass = s
		case "classes":
			classes, err := p.parseClasses()
			if err != nil {
				return err
			}
			rt.Classes = classes
		default:
			if err := p.skipValue(); err != nil {
				return err
			}
		}
		p.skipWS()
		if p.i >= len(p.data) {
			return p.fail("unterminated object")
		}
		ch := p.data[p.i]
		p.i++
		if ch == '}' {
			return nil
		}
		if ch != ',' {
			return p.fail("expected , or }")
		}
	}
}

func (p *jsonParser) parseClasses() (map[string]float64, error) {
	if err := p.expect('{'); err != nil {
		return nil, err
	}
	out := map[string]float64{}
	p.skipWS()
	if p.i < len(p.data) && p.data[p.i] == '}' {
		p.i++
		return out, nil
	}
	for {
		name, err := p.parseString()
		if err != nil {
			return nil, err
		}
		if err := p.expect(':'); err != nil {
			return nil, err
		}
		if err := p.expect('{'); err != nil {
			return nil, err
		}
		var rate float64
		p.skipWS()
		if p.i < len(p.data) && p.data[p.i] == '}' {
			p.i++
		} else {
			for {
				field, err := p.parseString()
				if err != nil {
					return nil, err
				}
				if err := p.expect(':'); err != nil {
					return nil, err
				}
				if field == "sec_per_m" {
					v, err := p.parseNumber()
					if err != nil {
						return nil, err
					}
					rate = v
				} else if err := p.skipValue(); err != nil {
					return nil, err
				}
				p.skipWS()
				if p.i >= len(p.data) {
					return nil, p.fail("unterminated object")
				}
				ch := p.data[p.i]
				p.i++
				if ch == '}' {
					break
				}
				if ch != ',' {
					return nil, p.fail("expected , or }")
				}
			}
		}
		out[name] = rate
		p.skipWS()
		if p.i >= len(p.data) {
			return nil, p.fail("unterminated object")
		}
		ch := p.data[p.i]
		p.i++
		if ch == '}' {
			return out, nil
		}
		if ch != ',' {
			return nil, p.fail("expected , or }")
		}
	}
}

// parseVenues decodes docs/data/venues.json (JSON array of Venue).
func parseVenues(data []byte) ([]query.Venue, error) {
	p := jsonParser{data: data}
	if err := p.expect('['); err != nil {
		return nil, fmt.Errorf("venues: %w", err)
	}
	venues := make([]query.Venue, 0, 4096)
	p.skipWS()
	if p.i < len(p.data) && p.data[p.i] == ']' {
		p.i++
	} else {
		for {
			v, err := p.parseVenue()
			if err != nil {
				return nil, fmt.Errorf("venues: %w", err)
			}
			venues = append(venues, v)
			p.skipWS()
			if p.i >= len(p.data) {
				return nil, fmt.Errorf("venues: unterminated array")
			}
			ch := p.data[p.i]
			p.i++
			if ch == ']' {
				break
			}
			if ch != ',' {
				return nil, fmt.Errorf("venues: %w", p.fail("expected , or ]"))
			}
		}
	}
	if err := p.finish(); err != nil {
		return nil, fmt.Errorf("venues: %w", err)
	}
	return venues, nil
}

func (p *jsonParser) parseVenue() (query.Venue, error) {
	var v query.Venue
	if err := p.expect('{'); err != nil {
		return v, err
	}
	p.skipWS()
	if p.i < len(p.data) && p.data[p.i] == '}' {
		p.i++
		return v, nil
	}
	for {
		key, err := p.parseString()
		if err != nil {
			return v, err
		}
		if err := p.expect(':'); err != nil {
			return v, err
		}
		switch key {
		case "name":
			s, err := p.parseString()
			if err != nil {
				return v, err
			}
			v.Name = s
		case "category":
			s, err := p.parseString()
			if err != nil {
				return v, err
			}
			v.Category = s
		case "lat":
			f, err := p.parseNumber()
			if err != nil {
				return v, err
			}
			v.Lat = f
		case "lon":
			f, err := p.parseNumber()
			if err != nil {
				return v, err
			}
			v.Lon = f
		case "node":
			f, err := p.parseNumber()
			if err != nil {
				return v, err
			}
			if f != math.Trunc(f) || f < -2147483648 || f > 2147483647 {
				return v, p.fail("venue node is not an integer")
			}
			v.Node = int(f)
		case "cuisine":
			s, err := p.parseString()
			if err != nil {
				return v, err
			}
			v.Cuisine = s
		case "area":
			s, err := p.parseString()
			if err != nil {
				return v, err
			}
			v.Area = s
		default:
			if err := p.skipValue(); err != nil {
				return v, err
			}
		}
		p.skipWS()
		if p.i >= len(p.data) {
			return v, p.fail("unterminated object")
		}
		ch := p.data[p.i]
		p.i++
		if ch == '}' {
			return v, nil
		}
		if ch != ',' {
			return v, p.fail("expected , or }")
		}
	}
}

// parsePoints decodes blrQuery's pointsJSON ([[lat,lon],...]).
func parsePoints(data []byte) ([]query.Point, error) {
	p := jsonParser{data: data}
	if err := p.expect('['); err != nil {
		return nil, fmt.Errorf("pointsJSON: %w", err)
	}
	points := make([]query.Point, 0, 5)
	p.skipWS()
	if p.i < len(p.data) && p.data[p.i] == ']' {
		p.i++
	} else {
		for {
			if err := p.expect('['); err != nil {
				return nil, fmt.Errorf("pointsJSON: %w", err)
			}
			lat, err := p.parseNumber()
			if err != nil {
				return nil, fmt.Errorf("pointsJSON: %w", err)
			}
			if err := p.expect(','); err != nil {
				return nil, fmt.Errorf("pointsJSON: %w", err)
			}
			lon, err := p.parseNumber()
			if err != nil {
				return nil, fmt.Errorf("pointsJSON: %w", err)
			}
			if err := p.expect(']'); err != nil {
				return nil, fmt.Errorf("pointsJSON: %w", err)
			}
			points = append(points, query.Point{Lat: lat, Lon: lon})
			p.skipWS()
			if p.i >= len(p.data) {
				return nil, fmt.Errorf("pointsJSON: unterminated array")
			}
			ch := p.data[p.i]
			p.i++
			if ch == ']' {
				break
			}
			if ch != ',' {
				return nil, fmt.Errorf("pointsJSON: %w", p.fail("expected , or ]"))
			}
		}
	}
	if err := p.finish(); err != nil {
		return nil, fmt.Errorf("pointsJSON: %w", err)
	}
	return points, nil
}

func appendJSONString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	const hex = "0123456789abcdef"
	for _, r := range s {
		switch r {
		case '"':
			dst = append(dst, '\\', '"')
		case '\\':
			dst = append(dst, '\\', '\\')
		case '\b':
			dst = append(dst, '\\', 'b')
		case '\f':
			dst = append(dst, '\\', 'f')
		case '\n':
			dst = append(dst, '\\', 'n')
		case '\r':
			dst = append(dst, '\\', 'r')
		case '\t':
			dst = append(dst, '\\', 't')
		default:
			if r < 0x20 {
				dst = append(dst, '\\', 'u', '0', '0', hex[byte(r)>>4], hex[byte(r)&0xf])
			} else {
				dst = utf8.AppendRune(dst, r)
			}
		}
	}
	return append(dst, '"')
}

func appendJSONFloat(dst []byte, v float64) []byte {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return append(dst, "null"...)
	}
	return strconv.AppendFloat(dst, v, 'f', -1, 64)
}

func errorJSON(msg string) string {
	buf := make([]byte, 0, len(msg)+32)
	buf = append(buf, `{"ok":false,"error":`...)
	buf = appendJSONString(buf, msg)
	buf = append(buf, '}')
	return string(buf)
}

func initOKJSON(nodes, edges int) string {
	buf := make([]byte, 0, 64)
	buf = append(buf, `{"ok":true,"nodes":`...)
	buf = strconv.AppendInt(buf, int64(nodes), 10)
	buf = append(buf, `,"edges":`...)
	buf = strconv.AppendInt(buf, int64(edges), 10)
	buf = append(buf, '}')
	return string(buf)
}

func queryResultJSON(res *query.Result) string {
	est := 128 + len(res.Features)*220 + len(res.Places)*160
	buf := make([]byte, 0, est)
	buf = append(buf, `{"ok":true,"result":{"features":[`...)
	for i := range res.Features {
		if i > 0 {
			buf = append(buf, ',')
		}
		f := &res.Features[i]
		buf = append(buf, `{"type":"Feature","properties":{"min":`...)
		buf = strconv.AppendInt(buf, int64(f.Properties.Min), 10)
		buf = append(buf, `,"kmh":`...)
		buf = strconv.AppendInt(buf, int64(f.Properties.Kmh), 10)
		buf = append(buf, `,"minor":`...)
		buf = strconv.AppendInt(buf, int64(f.Properties.Minor), 10)
		buf = append(buf, `,"cls":`...)
		buf = appendJSONString(buf, f.Properties.Cls)
		buf = append(buf, `},"geometry":{"type":"LineString","coordinates":[`...)
		for j, c := range f.Geometry.Coordinates {
			if j > 0 {
				buf = append(buf, ',')
			}
			buf = append(buf, '[')
			buf = appendJSONFloat(buf, c[0])
			buf = append(buf, ',')
			buf = appendJSONFloat(buf, c[1])
			buf = append(buf, ']')
		}
		buf = append(buf, `]}}`...)
	}
	buf = append(buf, `],"places":[`...)
	for i := range res.Places {
		if i > 0 {
			buf = append(buf, ',')
		}
		p := &res.Places[i]
		buf = append(buf, `{"name":`...)
		buf = appendJSONString(buf, p.Name)
		buf = append(buf, `,"category":`...)
		buf = appendJSONString(buf, p.Category)
		buf = append(buf, `,"lat":`...)
		buf = appendJSONFloat(buf, p.Lat)
		buf = append(buf, `,"lon":`...)
		buf = appendJSONFloat(buf, p.Lon)
		buf = append(buf, `,"min":`...)
		buf = strconv.AppendInt(buf, int64(p.Min), 10)
		buf = append(buf, `,"cuisine":`...)
		buf = appendJSONString(buf, p.Cuisine)
		buf = append(buf, `,"area":`...)
		buf = appendJSONString(buf, p.Area)
		buf = append(buf, '}')
	}
	buf = append(buf, `],"meta":{"points":[`...)
	for i, p := range res.Meta.Points {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '[')
		buf = appendJSONFloat(buf, p[0])
		buf = append(buf, ',')
		buf = appendJSONFloat(buf, p[1])
		buf = append(buf, ']')
	}
	buf = append(buf, `],"snaps":[`...)
	for i, p := range res.Meta.Snaps {
		if i > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, '[')
		buf = appendJSONFloat(buf, p[0])
		buf = append(buf, ',')
		buf = appendJSONFloat(buf, p[1])
		buf = append(buf, ']')
	}
	buf = append(buf, `],"snap_m":`...)
	buf = appendJSONFloat(buf, res.Meta.SnapM)
	buf = append(buf, `,"nodes":`...)
	buf = strconv.AppendInt(buf, int64(res.Meta.Nodes), 10)
	buf = append(buf, `,"edges":`...)
	buf = strconv.AppendInt(buf, int64(res.Meta.Edges), 10)
	buf = append(buf, `,"places":`...)
	buf = strconv.AppendInt(buf, int64(res.Meta.Places), 10)
	buf = append(buf, `,"seconds":`...)
	buf = appendJSONFloat(buf, res.Meta.Seconds)
	buf = append(buf, `,"worst_min":`...)
	buf = appendJSONFloat(buf, res.Meta.WorstMin)
	buf = append(buf, `}}}`...)
	return string(buf)
}
