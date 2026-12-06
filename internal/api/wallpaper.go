package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/Achno/gowall/config"
	request "github.com/Achno/gowall/pkg/requests"
)

type wallhavenResponse struct {
	Data []struct {
		Path   string `json:"path"`
		Purity string `json:"purity"`
	} `json:"data"`
}

func GetWallpaperOfTheDay() (string, error) {
	return getWallpaperOfTheDay(request.NewURLClient(config.WallpaperRequestTimeout), config.WallOfTheDayUrl)
}

func getWallpaperOfTheDay(client *request.Client, endpoint string) (string, error) {
	response, err := request.Get[wallhavenResponse](client, endpoint,
		request.WithHeader(request.Header{"User-Agent": "gowall/" + config.Version}),
		request.WithQuery(request.Query{
			"sorting":  "toplist",
			"topRange": "1d",
			"order":    "desc",
			"purity":   "100",
			"atleast":  "1920x1080",
		}),
	)
	if err != nil {
		var statusErr *request.StatusError
		if errors.As(err, &statusErr) {
			return "", fmt.Errorf("wallhaven: request failed (%s): %w", http.StatusText(statusErr.Code), err)
		}
		return "", fmt.Errorf("wallhaven: could not fetch the daily toplist: %w", err)
	}

	// Results are ranked by Wallhaven. Skip unusable entries without changing their order.
	for _, wallpaper := range response.Data {
		if wallpaper.Purity != "sfw" {
			continue
		}
		imageURL, err := url.Parse(wallpaper.Path)
		if err != nil || imageURL.Scheme != "https" || imageURL.User != nil ||
			!strings.EqualFold(imageURL.Host, "w.wallhaven.cc") ||
			!strings.HasPrefix(imageURL.Path, "/full/") ||
			!config.SupportedImageExtensions[strings.ToLower(path.Ext(imageURL.Path))] {
			continue
		}
		return imageURL.String(), nil
	}
	return "", fmt.Errorf("wallhaven: no safe-for-work wallpaper images found in the daily toplist")
}
