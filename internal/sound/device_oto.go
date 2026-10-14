//go:build windows || linux || darwin

package sound

import (
	"io"
	"time"

	"github.com/ebitengine/oto/v3"
)

func openDevice(r io.Reader) (Device, error) {
	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate:   SampleRate,
		ChannelCount: Channels,
		Format:       oto.FormatFloat32LE,
		BufferSize:   60 * time.Millisecond,
	})
	if err != nil {
		return nil, err
	}
	<-ready
	pl := ctx.NewPlayer(r)
	pl.SetBufferSize(SampleRate / 10 * Channels * 4) // 100 ms: volume changes are heard quickly
	return pl, nil
}
