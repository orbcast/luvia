package videocache

import "slices"

// span is a run of bytes, up to but without To.
type span struct{ From, To int64 }

// spans are runs in order, none touching another.
type spans []span

// with adds a run.
func (s spans) with(from, to int64) spans {
	if to <= from {
		return s
	}
	out := make(spans, 0, len(s)+1)
	for _, o := range s {
		if o.To < from || o.From > to {
			out = append(out, o)
			continue
		}
		from, to = min(from, o.From), max(to, o.To)
	}
	out = append(out, span{from, to})
	slices.SortFunc(out, func(a, b span) int { return int(min(max(a.From-b.From, -1), 1)) })
	return out
}

// until is how far the bytes from at on go without a gap: at itself when it is
// not held.
func (s spans) until(at int64) int64 {
	for _, o := range s {
		if o.From <= at && at < o.To {
			return o.To
		}
	}
	return at
}

// after is where the next run past at starts.
func (s spans) after(at int64) (int64, bool) {
	for _, o := range s {
		if o.From > at {
			return o.From, true
		}
	}
	return 0, false
}

func (s spans) total() int64 {
	var n int64
	for _, o := range s {
		n += o.To - o.From
	}
	return n
}
