package limiter

import (
	"context"
	"io"
	"time"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	"golang.org/x/time/rate"
)

type Writer struct {
	writer  buf.Writer
	limiter *rate.Limiter
	w       io.Writer
}

func (l *Limiter) RateWriter(writer buf.Writer, limiter *rate.Limiter) buf.Writer {
	return &Writer{
		writer:  writer,
		limiter: limiter,
	}
}

func (w *Writer) Close() error {
	return common.Close(w.writer)
}

func (w *Writer) WriteMultiBuffer(mb buf.MultiBuffer) error {
	ctx := context.Background()
	w.limiter.WaitN(ctx, int(mb.Len()))
	return w.writer.WriteMultiBuffer(mb)
}

// TimeoutReader wraps a buf.TimeoutReader with rate limiting. It is used by the
// DispatchLink path (e.g. VLESS inbound) where a single link transports both
// directions instead of the two-link Dispatch path.
type TimeoutReader struct {
	reader  buf.TimeoutReader
	limiter *rate.Limiter
}

func (l *Limiter) RateTimeoutReader(reader buf.TimeoutReader, limiter *rate.Limiter) buf.TimeoutReader {
	return &TimeoutReader{
		reader:  reader,
		limiter: limiter,
	}
}

func (r *TimeoutReader) wait(mb buf.MultiBuffer) {
	if !mb.IsEmpty() {
		r.limiter.WaitN(context.Background(), int(mb.Len()))
	}
}

func (r *TimeoutReader) ReadMultiBuffer() (buf.MultiBuffer, error) {
	mb, err := r.reader.ReadMultiBuffer()
	r.wait(mb)
	return mb, err
}

func (r *TimeoutReader) ReadMultiBufferTimeout(d time.Duration) (buf.MultiBuffer, error) {
	mb, err := r.reader.ReadMultiBufferTimeout(d)
	r.wait(mb)
	return mb, err
}
