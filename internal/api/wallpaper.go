package api

import (
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/Achno/gowall/config"
	request "github.com/Achno/gowall/pkg/requests"
)

type wallhavenResponse struct {
	Data []struct {
		Path string `json:"path"`
	} `json:"data"`
}

// GetWallpaperOfTheDay returns the full size image url of the top sfw wallpaper of the past day on wallhaven
func GetWallpaperOfTheDay() (string, error) {
	client := request.NewURLClient(config.WallpaperRequestTimeout)
	res, err := request.Get[wallhavenResponse](client, config.WallOfTheDayUrl,
		request.WithHeader(request.Header{"User-Agent": "gowall/" + config.Version}),
		request.WithQuery(request.Query{
			"sorting":  "toplist",
			"topRange": "1d",
			"purity":   "100", // sfw only
			"atleast":  "1920x1080",
		}),
	)
	if err != nil {
		return "", fmt.Errorf("wallhaven: %w", err)
	}

	// isFullImageURL reports if u is a full size wallhaven image in a format gowall supports
	isFullImageURL := func(u string) bool {
		parsed, err := url.Parse(u)
		if err != nil {
			return false
		}
		ext := strings.ToLower(path.Ext(parsed.Path))
		return parsed.Host == "w.wallhaven.cc" && config.SupportedImageExtensions[ext]
	}

	for _, wall := range res.Data {
		if isFullImageURL(wall.Path) {
			return wall.Path, nil
		}
	}
	return "", fmt.Errorf("wallhaven: there wasn't a top wallpaper today :( check later")
}
