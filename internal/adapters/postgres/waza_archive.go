package postgres

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Mirror Deck's STORE-only archive contract. Never extract paths or invoke a codec process.
func checkArchive(data []byte, sha string) (string, bool) {
	if len(data) < 22 || len(data) > MaxWaza {
		return "", false
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != sha {
		return "", false
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) < 1 || len(z.File) > 182 || z.Comment != "" {
		return "", false
	}
	files := map[string][]byte{}
	pos := 0
	dir := 0
	for _, f := range z.File {
		off, err := f.DataOffset()
		if err != nil || len(f.Name) > 32 || f.Flags != 0 || f.Method != zip.Store || len(f.Extra) != 0 || f.Comment != "" || off != int64(pos+30+len(f.Name)) || f.UncompressedSize64 == 0 || f.UncompressedSize64 > MaxWaza || f.CompressedSize64 != f.UncompressedSize64 || files[f.Name] != nil {
			return "", false
		}
		end := int(off) + int(f.UncompressedSize64)
		if end > len(data) || string(data[pos+30:off]) != f.Name || binary.LittleEndian.Uint32(data[pos+14:]) != f.CRC32 {
			return "", false
		}
		r, err := f.Open()
		if err != nil {
			return "", false
		}
		_, err = io.Copy(io.Discard, r)
		r.Close()
		if err != nil {
			return "", false
		}
		files[f.Name] = data[off:end]
		pos = end
		dir += 46 + len(f.Name)
	}
	if pos+dir+22 != len(data) {
		return "", false
	}
	// Reject alternative local headers or directory metadata that Deck's canonical reader rejects.
	cursor := pos
	pos = 0
	for _, f := range z.File {
		h := make([]byte, 30)
		binary.LittleEndian.PutUint32(h, 0x04034b50)
		h[4] = 20
		h[12] = 33
		binary.LittleEndian.PutUint32(h[14:], f.CRC32)
		binary.LittleEndian.PutUint32(h[18:], f.UncompressedSize)
		binary.LittleEndian.PutUint32(h[22:], f.UncompressedSize)
		h[26] = byte(len(f.Name))
		c := make([]byte, 46)
		binary.LittleEndian.PutUint32(c, 0x02014b50)
		c[4] = 20
		copy(c[6:], h[4:])
		binary.LittleEndian.PutUint32(c[42:], uint32(pos))
		if !bytes.Equal(h, data[pos:pos+30]) || !bytes.Equal(c, data[cursor:cursor+46]) || string(data[cursor+46:cursor+46+len(f.Name)]) != f.Name {
			return "", false
		}
		pos += 30 + len(f.Name) + int(f.UncompressedSize)
		cursor += 46 + len(f.Name)
	}
	end := make([]byte, 22)
	binary.LittleEndian.PutUint32(end, 0x06054b50)
	end[8] = byte(len(z.File))
	end[10] = end[8]
	binary.LittleEndian.PutUint32(end[12:], uint32(dir))
	binary.LittleEndian.PutUint32(end[16:], uint32(pos))
	if !bytes.Equal(end, data[cursor:]) {
		return "", false
	}
	manifest := files["manifest.json"]
	delete(files, "manifest.json")
	if len(manifest) > 65536 || !utf8.Valid(manifest) {
		return "", false
	}
	var m map[string]any
	if json.Unmarshal(manifest, &m) != nil || len(m) != 7 || m["version"] != 1.0 {
		return "", false
	}
	_, k := m["kind"]
	_, s := m["sound"]
	count := integer(m["count"], 0, 180)
	if !k || !s || count < 0 || integer(m["fps"], 1, 60) < 0 {
		return "", false
	}
	timeline, _ := m["timeline"].(map[string]any)
	name, ok := validTimeline(timeline, m["kind"] != nil)
	if !ok || integer(m["offset"], 0, 10000) < 0 || m["offset"].(float64) >= timeline["duration"].(float64) {
		return "", false
	}
	media := 0
	pixels := 0
	switch m["kind"] {
	case nil:
		if count != 0 {
			return "", false
		}
	case "png":
		if count == 0 {
			return "", false
		}
		for i := range count {
			path := fmt.Sprintf("frames/%03d.png", i)
			raw := files[path]
			delete(files, path)
			media += len(raw)
			cfg, err := png.DecodeConfig(bytes.NewReader(raw))
			if err != nil || cfg.Width > 4096 || cfg.Height > 4096 {
				return "", false
			}
			pixels += cfg.Width * cfg.Height
			if pixels > 48000000 {
				return "", false
			}
			if _, err = png.Decode(bytes.NewReader(raw)); err != nil {
				return "", false
			}
		}
	case "webp":
		raw := files["image.webp"]
		delete(files, "image.webp")
		media += len(raw)
		if count != 1 || !webpDimensions(raw) {
			return "", false
		}
	default:
		return "", false
	}
	if m["sound"] != nil {
		ext, _ := m["sound"].(string)
		path := "sound." + ext
		b := files[path]
		delete(files, path)
		media += len(b)
		if len(b) < 12 || len(b) > 8<<20 {
			return "", false
		}
		switch ext {
		case "wav":
			if string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" || len(b) < 44 || int(binary.LittleEndian.Uint32(b[4:]))+8 != len(b) {
				return "", false
			}
		case "ogg":
			if string(b[:4]) != "OggS" {
				return "", false
			}
		case "mp3":
			if string(b[:3]) != "ID3" && !(b[0] == 255 && b[1]&224 == 224) {
				return "", false
			}
		default:
			return "", false
		}
	}
	return name, len(files) == 0 && media <= 32<<20
}

func webpDimensions(b []byte) bool {
	le := binary.LittleEndian
	if len(b) < 30 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" || int(le.Uint32(b[4:]))+8 != len(b) {
		return false
	}
	w, h, n := 0, 0, 0
	switch string(b[12:16]) {
	case "VP8X":
		w = 1 + int(le.Uint32(b[24:])&0xffffff)
		h = 1 + int(le.Uint32(b[26:])>>8)
	case "VP8 ":
		w = int(le.Uint16(b[26:]) & 16383)
		h = int(le.Uint16(b[28:]) & 16383)
	case "VP8L":
		v := le.Uint32(b[21:])
		w = 1 + int(v&16383)
		h = 1 + int(v>>14&16383)
	default:
		return false
	}
	for p := 12; p < len(b); {
		if len(b)-p < 8 {
			return false
		}
		size := int(le.Uint32(b[p+4:]))
		if size <= 0 || p+8+size+size%2 > len(b) {
			return false
		}
		switch string(b[p : p+4]) {
		case "ANMF", "VP8 ", "VP8L":
			n++
		}
		p += 8 + size + size%2
	}
	return w > 0 && h > 0 && w <= 4096 && h <= 4096 && n > 0 && n <= 180 && w*h*n <= 48000000
}

func integer(v any, min, max int) int {
	f, ok := v.(float64)
	if !ok || f < float64(min) || f > float64(max) || float64(int(f)) != f {
		return -1
	}
	return int(f)
}
func number(v any, min, max float64) bool { f, ok := v.(float64); return ok && f >= min && f <= max }
func fields(m map[string]any, allowed string) bool {
	for key := range m {
		if key == "" || strings.Contains(key, " ") || !strings.Contains(" "+allowed+" ", " "+key+" ") {
			return false
		}
	}
	return true
}

var assetKey = regexp.MustCompile("^[a-z][a-z0-9-]{0,30}$")
var polygon = regexp.MustCompile("^M -?[0-9]{1,3} -?[0-9]{1,3}( L -?[0-9]{1,3} -?[0-9]{1,3}){2,64} Z$")
var colorHex = regexp.MustCompile("^#[a-fA-F0-9]{6}$")

func validTimeline(t map[string]any, image bool) (string, bool) {
	name, _ := t["name"].(string)
	d, _ := t["duration"].(float64)
	curve, _ := t["curve"].([]any)
	layers, _ := t["layers"].([]any)
	if !fields(t, "version name duration curve layers sounds assets") || t["version"] != 1.0 || strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) || len(utf16.Encode([]rune(name))) > 32 || d < 200 || d > 10000 || len(curve) != 2 || !number(curve[0], -1, 1) || !number(curve[1], -1, 1) || len(layers) < 1 || len(layers) > 16 {
		return "", false
	}
	refs, ok := t["assets"].(map[string]any)
	if _, has := t["assets"]; has && !ok || len(refs) > 12 {
		return "", false
	}
	for key, v := range refs {
		path, _ := v.(string)
		if !assetKey.MatchString(key) || len(path) > 1200 || !polygon.MatchString(path) {
			return "", false
		}
	}
	hasImage := false
	for _, raw := range layers {
		l, _ := raw.(map[string]any)
		start, _ := l["start"].(float64)
		color, _ := l["color"].(string)
		if !fields(l, "shape start end from to size color ease asset rotation scaleTo opacity") || !number(l["start"], 0, d-1) || !number(l["end"], start+1, d) || !number(l["from"], 0, 1) || !number(l["size"], 1, 160) || !colorHex.MatchString(color) {
			return "", false
		}
		for key, bounds := range map[string][2]float64{"to": {0, 1}, "rotation": {-1440, 1440}, "opacity": {0, 1}, "scaleTo": {0, 4}} {
			if v, ok := l[key]; ok && !number(v, bounds[0], bounds[1]) {
				return "", false
			}
		}
		if ease, ok := l["ease"]; ok {
			switch ease {
			case "in", "out", "linear", "smooth":
			default:
				return "", false
			}
		}
		if _, ok := l["asset"]; ok && l["shape"] != "sprite" {
			return "", false
		}
		switch l["shape"] {
		case "image":
			hasImage = true
		case "sprite":
			key, _ := l["asset"].(string)
			if _, ok := refs[key]; !ok {
				return "", false
			}
		case "ring", "sparks", "trail", "dragon", "comet", "lightning":
		default:
			return "", false
		}
	}
	sounds, ok := t["sounds"].([]any)
	if _, has := t["sounds"]; has && !ok || len(sounds) > 8 {
		return "", false
	}
	for _, raw := range sounds {
		s, _ := raw.(map[string]any)
		at, _ := s["at"].(float64)
		if !fields(s, "at ms hz toHz") || !number(s["at"], 0, d-10) || !number(s["ms"], 10, min(1500, d-at)) || !number(s["hz"], 40, 4000) || !number(s["toHz"], 40, 4000) {
			return "", false
		}
	}
	return strings.TrimSpace(name), hasImage == image
}
