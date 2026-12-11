package mrs

import (
	"errors"
	"net/netip"

	"go4.org/netipx"
)

func walkIPRanges(w *wire, sink *ruleSink) error {
	ranges, err := w.table(32, maxPreviewRules)
	if err != nil {
		return err
	}
	if len(ranges) > 0 {
		sink.reserve(len(ranges) / 32)
	}
	var buf [64]byte
	var prefixes []netip.Prefix
	for len(ranges) > 0 {
		from := netip.AddrFrom16([16]byte(ranges[:16])).Unmap()
		to := netip.AddrFrom16([16]byte(ranges[16:32])).Unmap()
		r := netipx.IPRangeFrom(from, to)
		if !r.IsValid() {
			return errors.New("invalid IP range")
		}
		prefixes = r.AppendPrefixes(prefixes[:0])
		for _, p := range prefixes {
			if err := sink.emit(p.AppendTo(buf[:0])); err != nil {
				return err
			}
		}
		ranges = ranges[32:]
	}
	return nil
}
