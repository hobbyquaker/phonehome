package feeder

import (
	"slices"

	"github.com/hobbyquaker/phonehome/internal/wire"
)

// slot is how coarse the time of what waits may become: the server's finest one.
const slot = 300

// Buffer keeps reports until the server has them. While it is away, the reports of five minutes are folded into one;
// when the buffer is full the oldest go, and their number is reported.
type Buffer struct {
	Max int // rows and devices together

	list []*wire.Report
	size int
	lost int
	// The first one has been sent without an answer: the server may have it. It must stay as it is, so that the same
	// number means the same content.
	tried bool
}

func weight(r *wire.Report) int { return len(r.Rows) + len(r.Devices) + 1 }

// Add takes a report.
func (b *Buffer) Add(r *wire.Report) {
	last := len(b.list) - 1
	if last >= 0 && (last > 0 || !b.tried) && b.list[last].To/slot == r.To/slot && b.list[last].From <= r.From &&
		len(b.list[last].Rows)+len(r.Rows) <= wire.MaxRows && len(b.list[last].Devices)+len(r.Devices) <= wire.MaxDevices {
		b.size -= weight(b.list[last])
		fold(b.list[last], r)
		b.size += weight(b.list[last])
	} else {
		b.list = append(b.list, r)
		b.size += weight(r)
	}
	for b.size > b.Max && len(b.list) > 1 {
		b.drop()
		b.lost++
	}
}

func (b *Buffer) drop() {
	b.size -= weight(b.list[0])
	b.list, b.tried = slices.Delete(b.list, 0, 1), false
}

// Next returns the report to send, or nil.
func (b *Buffer) Next() *wire.Report {
	if len(b.list) == 0 {
		return nil
	}
	if !b.tried {
		b.list[0].Status.LostReports += b.lost
		b.lost, b.tried = 0, true
	}
	return b.list[0]
}

// Done removes the report Next returned. lost says that the server did not take it.
func (b *Buffer) Done(lost bool) {
	b.drop()
	if lost {
		b.lost++
	}
}

// Len is the number of reports that wait.
func (b *Buffer) Len() int { return len(b.list) }

// Reduce folds what waits about these devices into one sum each: they may no longer be looked at closely.
func (b *Buffer) Reduce(macs []MAC) {
	for _, r := range b.list {
		b.size -= weight(r)
		index := map[int]bool{}
		for i, d := range r.Devices {
			index[i] = slices.ContainsFunc(macs, func(m MAC) bool { return m.String() == d.MAC })
		}
		for i := range r.Rows {
			if x := &r.Rows[i]; index[x.Dev] {
				x.Net, x.Class, x.Hosts = "", "", nil
			}
		}
		merge(r)
		b.size += weight(r)
	}
}

type rowKey struct {
	dev        int
	net, class string
	h          [wire.MaxHosts]string
}

// merge adds up rows with the same key.
func merge(r *wire.Report) {
	at, out := map[rowKey]int{}, r.Rows[:0]
	for _, x := range r.Rows {
		k := rowKey{dev: x.Dev, net: x.Net, class: x.Class}
		copy(k.h[:], x.Hosts)
		if i, ok := at[k]; ok {
			out[i].Up, out[i].Down, out[i].Conns = out[i].Up+x.Up, out[i].Down+x.Down, out[i].Conns+x.Conns
			continue
		}
		at[k] = len(out)
		out = append(out, x)
	}
	r.Rows = out
}

func fold(into, r *wire.Report) {
	index := map[string]int{}
	for i, d := range into.Devices {
		index[d.MAC] = i
	}
	for _, x := range r.Rows {
		d := r.Devices[x.Dev]
		i, ok := index[d.MAC]
		if !ok {
			i = len(into.Devices)
			index[d.MAC] = i
			into.Devices = append(into.Devices, d)
		}
		x.Dev = i
		into.Rows = append(into.Rows, x)
	}
	for _, d := range r.Devices {
		if _, ok := index[d.MAC]; !ok {
			index[d.MAC] = len(into.Devices)
			into.Devices = append(into.Devices, d)
		}
	}
	merge(into)
	into.To = r.To
	s, o := r.Status, into.Status
	s.Skipped += o.Skipped
	s.Aborted += o.Aborted
	s.Failed += o.Failed
	s.Restarts += o.Restarts
	s.LostEvents += o.LostEvents
	s.LostNames += o.LostNames
	s.LostReports += o.LostReports
	s.UnknownUp += o.UnknownUp
	s.UnknownDown += o.UnknownDown
	s.LateUp += o.LateUp
	s.LateDown += o.LateDown
	s.ClockJump += o.ClockJump
	into.Status = s
}
