package config

// PreviewMode applies the CLI override first. Omitted settings inherit EnableImagePreviewing.
func (o *Options) PreviewMode(ext, override string) string {
	if override != "" {
		if override == "true" {
			return "auto"
		}
		return "off"
	}

	mode := o.Preview.Images
	switch {
	case SupportedAnimatedImageExtensions[ext]:
		mode = o.Preview.GIFs
	case SupportedVideoExtensions[ext]:
		mode = o.Preview.Videos
	}
	if mode != "" {
		return mode
	}
	if !o.EnableImagePreviewing {
		return "off"
	}
	return "auto"
}
