package video

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"

	"github.com/Achno/gowall/internal/backends/cli"
)

type videoInfo struct {
	Width, Height int
	Transfer      string `json:"color_transfer"`
	FrameRate     string `json:"r_frame_rate"`
	AverageRate   string `json:"avg_frame_rate"`
	Frames        string `json:"nb_frames"`
}

// ffprobe is optional. Without it, assume an even-sized SDR source and allow
// for variable timing.
func probeInput(ctx context.Context, input string) (videoInfo, error) {
	data, err := cli.New("ffprobe").
		Args("-v", "error", "-f", "mov", "-select_streams", "V:0").
		Args("-show_entries", "stream=width,height,color_transfer,r_frame_rate,avg_frame_rate,nb_frames").
		Args("-of", "json", input).
		Output(ctx)
	if errors.Is(err, exec.ErrNotFound) {
		return videoInfo{}, nil
	}
	if err != nil {
		return videoInfo{}, err
	}
	var info struct {
		Streams []videoInfo
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return videoInfo{}, fmt.Errorf("reading ffprobe output: %w", err)
	}
	if len(info.Streams) == 0 {
		return videoInfo{}, fmt.Errorf("MP4 has no video stream")
	}
	stream := info.Streams[0]
	if stream.Transfer == "smpte2084" || stream.Transfer == "arib-std-b67" {
		return videoInfo{}, fmt.Errorf("HDR video is unsupported, use an SDR MP4")
	}
	return stream, nil
}
