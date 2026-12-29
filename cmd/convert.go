/*
Copyright © 2024 Achnologia <EMAIL ADDRESS>
*/
package cmd

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/Achno/gowall/config"
	cpkg "github.com/Achno/gowall/internal/backends/color"
	"github.com/Achno/gowall/internal/image"
	imageio "github.com/Achno/gowall/internal/image_io"
	"github.com/Achno/gowall/internal/logger"
	"github.com/Achno/gowall/utils"
	"github.com/spf13/cobra"
)

func BuildConvertCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "convert [INPUT]",
		Short: "Recolor images, animated GIFs and MP4 videos, or change an image's format",
		Long: `Recolor an image or change its format. Theme and mono conversions keep GIFs
animated. Choosing a still output format saves the first frame.
When reading from stdin, use --format gif to keep the animation.

Recolor SDR MP4 files with a theme or --mode mono. Requires FFmpeg with
haldclut and libx264. Video is re-encoded as H.264 and audio tracks are copied.
MP4s keep their format. Omit --format and use an .mp4 filename for --output
when converting a single video. Batches write to an output directory.
By default, single MP4 previews use mpv in terminals with Kitty graphics support.
Press q to quit playback or use --preview false to skip it.`,
		Example: `  gowall convert animation.gif -t catppuccin
  gowall convert animation.gif -t nord --mode palette
  gowall convert animation.gif --mode mono --color "#cba6f7"
  gowall convert video.mp4 -t catppuccin --output themed.mp4`,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return ValidateParseConvertCmd(cmd, shared, args)
		},
		Run: RunConvertCmd,
	}

	flags := cmd.Flags()
	var (
		theme     string
		colorPair []string
		mode      string
		monoColor string
	)

	flags.StringVarP(&theme, "theme", "t", "", "Usage : --theme [ThemeName] or [PATH to Json file containing theme]")
	flags.StringVarP(&shared.Format, "format", "f", "", "Image output format (png, webp, jpg, jpeg, avif, or gif when recoloring a GIF)")
	flags.StringSliceVarP(&colorPair, "replace", "r", nil, "Usage: --replace #FromColor,#ToColor")
	flags.StringVarP(&mode, "mode", "m", image.ModeShading, "Usage: --mode "+strings.Join(image.ListThemeConverterModes(), "|")+", shading keeps every pixel's lightness and takes the --theme colors, palette moves every color toward the --theme colors, lightness included, mono keeps the lightness and uses one --color")
	flags.StringVarP(&monoColor, "color", "c", "", "Usage: --mode mono --color #cba6f7, the color mono mode uses")

	cmd.RegisterFlagCompletionFunc("theme", themeCompletion)
	cmd.RegisterFlagCompletionFunc("mode", modeCompletion)

	addGlobalFlags(cmd)

	return cmd
}

func RunConvertCmd(cmd *cobra.Command, args []string) {
	imageOps, err := imageio.DetermineImageOperations(shared, args, cmd)
	utils.HandleError(err, "Error")

	theme, err := cmd.Flags().GetString("theme")
	utils.HandleError(err, "Error")
	colorPair, err := cmd.Flags().GetStringSlice("replace")
	utils.HandleError(err, "Error")
	mode, err := cmd.Flags().GetString("mode")
	utils.HandleError(err, "Error")
	monoColor, err := cmd.Flags().GetString("color")
	utils.HandleError(err, "Error")

	// the nn backend set in the config has no shading, so it keeps using the palette mode unless --mode is given
	if !cmd.Flags().Changed("mode") && config.GowallConfig.ColorCorrectionBackend == "nn" {
		mode = image.ModePalette
	}

	var processor image.ImageProcessor

	// Determine which processor to use
	if len(theme) > 0 || mode == image.ModeMono {
		processor = &image.ThemeConverter{Mode: mode, Color: monoColor}
	} else if len(colorPair) > 0 {
		logger.Print("Replacing color...")
		processor = &image.ReplaceProcessor{}

		// Configure ReplaceProcessor if color pairs are provided
		if len(colorPair) < 2 {
			utils.HandleError(fmt.Errorf("specify both the color to be replaced and the replacement color"), "Error")
		}

		replaceProcessor, ok := processor.(*image.ReplaceProcessor)
		if ok {
			replaceProcessor.FromColor = colorPair[0]
			replaceProcessor.ToColor = colorPair[1]
			replaceProcessor.Threshold = 8.5
			if len(colorPair) > 2 {
				threshold, err := strconv.ParseFloat(colorPair[2], 64)
				utils.HandleError(err, "Error: either specify the threshold or remove the comma")
				replaceProcessor.Threshold = threshold
			}
		}
	} else {
		processor = &image.NoOpImageProcessor{}
	}

	logger.Print("Processing files...")
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer cmd.SetContext(cmd.Context())
	cmd.SetContext(ctx)
	processedImages, err := image.ProcessImgs(processor, imageOps, image.ProcessOptions{
		Context: ctx,
		Theme:   theme,
	})
	utils.HandleError(err, "Error")

	openImageInViewer(cmd, shared, args, processedImages[0])
}

func ValidateParseConvertCmd(cmd *cobra.Command, flags config.GlobalSubCommandFlags, args []string) error {
	if err := validateInput(flags, args); err != nil {
		return err
	}

	inputs := flags.InputFiles
	if !isInputBatch(flags) {
		inputs = args[:1]
		video := strings.EqualFold(filepath.Ext(args[0]), ".mp4")
		if video && imageio.IsStdoutOutput(flags, args) {
			return fmt.Errorf("MP4 output requires an .mp4 file")
		}
		if out := flags.OutputDestination; out != "" && video != strings.EqualFold(filepath.Ext(out), ".mp4") {
			return fmt.Errorf("MP4 recoloring requires an .mp4 input and an .mp4 output")
		}
	}
	if strings.EqualFold(flags.Format, "mp4") {
		return fmt.Errorf("omit --format for MP4 files, videos keep their .mp4 extension")
	}
	if cmd.Flags().Changed("format") {
		for _, path := range inputs {
			if strings.EqualFold(filepath.Ext(path), ".mp4") {
				return fmt.Errorf("cannot use --format with an .mp4 input")
			}
		}
	}

	theme, _ := cmd.Flags().GetString("theme")
	colorPair, _ := cmd.Flags().GetStringSlice("replace")

	if len(theme) > 0 && len(colorPair) > 0 {
		return fmt.Errorf("cannot use both the --theme and --replace flags together")
	}

	mode, _ := cmd.Flags().GetString("mode")
	monoColor, _ := cmd.Flags().GetString("color")

	switch mode {
	case image.ModePalette, image.ModeShading:
		if cmd.Flags().Changed("mode") && len(theme) == 0 {
			return fmt.Errorf("--mode %s needs a --theme", mode)
		}
		if len(monoColor) > 0 {
			return fmt.Errorf("--color is only used with --mode mono")
		}
	case image.ModeMono:
		if len(monoColor) == 0 {
			return fmt.Errorf("--mode mono needs a --color, ie --color #cba6f7")
		}
		if _, err := cpkg.HexToRGBA(monoColor); err != nil {
			return fmt.Errorf("--color %s is not a hex color: %w", monoColor, err)
		}
		if len(theme) > 0 || len(colorPair) > 0 {
			return fmt.Errorf("--mode mono uses --color only, it cannot be used with --theme or --replace")
		}
	default:
		return fmt.Errorf("unknown --mode %s, use one of: %s", mode, strings.Join(image.ListThemeConverterModes(), ", "))
	}

	return nil
}

func themeCompletion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	return image.ListThemes(), cobra.ShellCompDirectiveNoFileComp
}

func modeCompletion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	return image.ListThemeConverterModes(), cobra.ShellCompDirectiveNoFileComp
}

func init() {
	rootCmd.AddCommand(BuildConvertCmd())
}
