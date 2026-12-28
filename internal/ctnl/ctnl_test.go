package ctnl

import (
	"encoding/binary"
	"net/netip"
	"testing"
)

func attr(typ uint16, v ...byte) []byte {
	b := binary.NativeEndian.AppendUint16(nil, uint16(len(v)+4))
	b = append(binary.NativeEndian.AppendUint16(b, typ), v...)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

func join(l ...[]byte) (out []byte) {
	for _, x := range l {
		out = append(out, x...)
	}
	return out
}

func flow() []byte {
	tuple := func(typ uint16, src, dst []byte, sport, dport byte) []byte {
		return attr(typ, join(attr(1|0x8000, join(attr(1, src...), attr(2, dst...))...), attr(2|0x8000, join(attr(1, 6), attr(2, 0, sport), attr(3, 0, dport))...))...)
	}
	return join([]byte{2, 0, 0, 0}, tuple(1, []byte{192, 0, 2, 5}, []byte{198, 18, 0, 1}, 9, 80), tuple(2, []byte{10, 0, 0, 1}, []byte{192, 0, 2, 5}, 80, 9),
		attr(9, attr(2, 0, 0, 0, 0, 0, 0, 1, 0)...), attr(10, attr(2, 0, 0, 0, 0, 0, 0, 2, 1)...), attr(12, 0, 0, 0, 7), attr(99, 1, 2, 3))
}

func TestParseFlow(t *testing.T) {
	var f Flow
	if err := ParseFlow(flow(), &f); err != nil {
		t.Fatal(err)
	}
	want := Flow{ID: 7, Proto: 6, OrigSrc: netip.MustParseAddr("192.0.2.5"), OrigDst: netip.MustParseAddr("198.18.0.1"), ReplySrc: netip.MustParseAddr("10.0.0.1"),
		SrcPort: 9, DstPort: 80, Counted: true, OrigBytes: 256, ReplyBytes: 513}
	if f != want {
		t.Errorf("%+v", f)
	}
	for i := range flow() { // cut anywhere: an error or a smaller truth, never a panic
		ParseFlow(flow()[:i], &f) //nolint:errcheck
	}
}

func FuzzParseFlow(f *testing.F) {
	f.Add(flow())
	f.Fuzz(func(_ *testing.T, b []byte) {
		var x Flow
		ParseFlow(b, &x) //nolint:errcheck
	})
}
