package vt

import (
	"bytes"
	"strconv"
)

// maxOSC bounds how much of an unterminated OSC is held back across writes;
// longer ones are passed through unchanged.
const maxOSC = 8192

// oscFilter works around cvt's OSC parser, which ends an OSC string at the
// first non-ASCII byte and prints the rest as text (a "✳ Fix bug" title
// leaked onto the screen). It takes title sequences (OSC 0/1/2) out of the
// stream and reports them itself, drops other OSC sequences carrying
// non-ASCII bytes, and passes everything else through. Sequences split
// across writes are held back until complete.
type oscFilter struct {
	pending []byte
	title   func(string)
}

// filter returns the bytes to feed to the emulator.
func (f *oscFilter) filter(p []byte) []byte {
	data := p
	if len(f.pending) > 0 {
		data = make([]byte, 0, len(f.pending)+len(p))
		data = append(append(data, f.pending...), p...)
		f.pending = nil
	}
	var out []byte
	for len(data) > 0 {
		i := bytes.IndexByte(data, 0x1b)
		if i < 0 {
			return append(out, data...)
		}
		out = append(out, data[:i]...)
		data = data[i:]
		if len(data) < 2 {
			f.pending = append([]byte(nil), data...) // lone ESC: wait for more
			return out
		}
		if data[1] != ']' {
			out = append(out, data[:2]...)
			data = data[2:]
			continue
		}
		body, n, ok := oscEnd(data[2:])
		if !ok {
			if len(data) > maxOSC {
				return append(out, data...)
			}
			f.pending = append([]byte(nil), data...)
			return out
		}
		seq := data[:2+n]
		data = data[2+n:]
		cmd, payload, _ := bytes.Cut(body, []byte{';'})
		switch c, err := strconv.Atoi(string(cmd)); {
		case err == nil && c <= 2:
			if f.title != nil {
				f.title(string(payload))
			}
		case isASCII(body):
			out = append(out, seq...)
		}
	}
	return out
}

// oscEnd finds the terminator (BEL or ESC \) of an OSC body; n counts the
// body plus terminator.
func oscEnd(b []byte) (body []byte, n int, ok bool) {
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case 0x07:
			return b[:i], i + 1, true
		case 0x1b:
			if i+1 >= len(b) {
				return nil, 0, false
			}
			if b[i+1] == '\\' {
				return b[:i], i + 2, true
			}
			// ESC without '\' aborts the OSC; treat it as the end.
			return b[:i], i, true
		}
	}
	return nil, 0, false
}

func isASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}
