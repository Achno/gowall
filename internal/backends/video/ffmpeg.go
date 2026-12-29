// Package video applies a gowall Hald CLUT to an MP4 using FFmpeg.
package video

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/Achno/gowall/internal/backends/cli"
	"github.com/Achno/gowall/internal/backends/fastpng"
	"github.com/Achno/gowall/internal/logger"
)

// Recolor streams the CLUT through stdin so FFmpeg can seek in the source video.
func Recolor(ctx context.Context, input, output string, clut *image.RGBA) error {
	info, err := probeInput(ctx, input)
	if err != nil {
		return err
	}

	var table bytes.Buffer
	if err := fastpng.Encode(&table, clut); err != nil {
		return fmt.Errorf("encoding the video CLUT: %w", err)
	}

	return cli.WithOutputFile(output, func(tmp string) error {
		return recolorCommand(input, tmp, info).
			Stdin(&table).
			OnStdout(progress(filepath.Base(input), info.Frames)).
			Run(ctx)
	})
}

func recolorCommand(input, output string, info videoInfo) *cli.Command {
	cpus := runtime.GOMAXPROCS(0)
	// Budget 75% of logical CPUs for filtering since decoding and encoding also run concurrently.
	filterThreads := strconv.Itoa(min(12, max(1, cpus*3/4)))
	encoderThreads := strconv.Itoa(min(6, cpus))
	pixFmt := "yuv420p"
	if info.Width%2 != 0 || info.Height%2 != 0 {
		pixFmt = "yuv444p" // libx264 needs even dimensions for 4:2:0
	}

	cmd := cli.New("ffmpeg").
		Args("-hide_banner", "-loglevel", "error", "-xerror", "-nostdin", "-y").
		Args("-nostats", "-stats_period", "2", "-progress", "pipe:1").
		Args("-filter_complex_threads", filterThreads).
		Args("-threads:v", "2", "-noautorotate", "-f", "mov", "-i", input).
		Args("-f", "image2pipe", "-c:v", "png", "-i", "pipe:0").
		Args("-filter_complex", "[0:V:0][1:v:0]haldclut=clut=first:interp=trilinear[v]").
		Args("-map", "[v]", "-map", "0:a?", "-c:a", "copy").
		Args("-c:v", "libx264", "-crf", "18", "-preset", "veryfast").
		Args("-threads:v", encoderThreads, "-rc-lookahead", "15").
		Args("-fps_mode:v", "passthrough", "-enc_time_base:v", "demux").
		Args("-abort_on", "empty_output_stream", "-pix_fmt", pixFmt)

	if info.FrameRate == "" || info.FrameRate != info.AverageRate {
		// Reordering frames can change the final duration on variable-rate input.
		cmd.Args("-bf", "0")
	}
	return cmd.Args(output)
}

func progress(name, frames string) func(string) {
	if frames != "" {
		frames = "/" + frames
	}
	return func(line string) {
		if frame, ok := strings.CutPrefix(line, "frame="); ok {
			logger.Printf("Recoloring %s, frame %s%s", name, frame, frames)
		}
	}
}
