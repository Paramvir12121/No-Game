//go:build (windows || linux || darwin) && !android

package sound

import (
	"io"
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

// oto allows one context per process, so it is made once; a failure to
// make it is final.
var (
	otoOnce sync.Once
	otoCtx  *oto.Context
	otoErr  error
)

func openDevice(r io.Reader) (Device, error) {
	otoOnce.Do(func() {
		ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
			SampleRate:   SampleRate,
			ChannelCount: Channels,
			Format:       oto.FormatFloat32LE,
			BufferSize:   60 * time.Millisecond,
		})
		if err != nil {
			otoErr = err
			return
		}
		<-ready
		// Opening the device happens after NewContext returns; a failure
		// (no usable audio driver) only shows here.
		if err := ctx.Err(); err != nil {
			otoErr = err
			return
		}
		otoCtx = ctx
	})
	if otoErr != nil {
		return nil, otoErr
	}
	pl := otoCtx.NewPlayer(r)
	pl.SetBufferSize(SampleRate / 10 * Channels * 4) // 100 ms: volume changes are heard quickly
	return &otoDevice{ctx: otoCtx, pl: pl}, nil
}

// otoDevice plays through oto. Pausing the player alone leaves the audio
// stream running: the device keeps asking for (silent) samples about 100
// times a second, for ever, which costs battery. Pausing also suspends the
// context, which stops that.
type otoDevice struct {
	ctx *oto.Context
	pl  *oto.Player
}

func (d *otoDevice) Play() error {
	if err := d.ctx.Err(); err != nil {
		return err // the device stopped working
	}
	if err := d.ctx.Resume(); err != nil {
		return err
	}
	d.pl.Play()
	return nil
}

func (d *otoDevice) Pause() {
	d.pl.Pause()
	d.ctx.Suspend()
}
