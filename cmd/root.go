/*
Copyright © 2024 Achnologia <EMAIL ADDRESS>
*/
package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Achno/gowall/config"
	"github.com/Achno/gowall/internal/api"
	"github.com/Achno/gowall/internal/backends/video"
	"github.com/Achno/gowall/internal/image"
	imageio "github.com/Achno/gowall/internal/image_io"
	"github.com/Achno/gowall/internal/logger"
	"github.com/Achno/gowall/utils"
	"github.com/spf13/cobra"
)

var (
	shared           config.GlobalSubCommandFlags
	versionFlag      bool
	wallOfTheDayFlag bool
)

func isInputBatch(flags config.GlobalSubCommandFlags) bool {
	return len(flags.InputFiles) > 0 || len(flags.InputDir) > 0
}

func openImageInViewer(cmd *cobra.Command, flags config.GlobalSubCommandFlags, args []string, path string) {
	if imageio.IsStdoutOutput(flags, args) {
		return
	}

	if isInputBatch(flags) && !imageio.IsMultiInputSingleOutputCommand(cmd.Name()) {
		return
	}

	ext := strings.ToLower(filepath.Ext(path))
	//TODO: honestly pretty hacky way to put it here, might want to refactor to before,after hooks or some shi
	if ext != ".mp4" {
		saveLastRun(cmd, args, path)
	}

	if cmd.Flags().Changed("preview") {
		config.GowallConfig.EnableImagePreviewing = flags.PreviewFlag == "true"
	}

	var err error
	switch ext {
	case ".mp4":
		if config.GowallConfig.EnableImagePreviewing {
			err = video.Preview(cmd.Context(), path)
		}
	case ".gif":
		err = image.OpenGifInViewer(path)
	default:
		err = image.OpenImageInViewer(path)
	}

	if err != nil {
		logger.Error("Error opening preview: ", err)
	}
}

// saveLastRun remembers the input and output of single image commands for `gowall compare` without args.
func saveLastRun(cmd *cobra.Command, args []string, output string) {
	if len(args) == 0 || imageio.IsMultiInputSingleOutputCommand(cmd.Name()) {
		return
	}
	// skips stdin `-` and args that aren't files like `gowall color gradient``
	if info, err := os.Stat(args[0]); err != nil || info.IsDir() {
		return
	}
	original, err := filepath.Abs(args[0])
	if err != nil {
		return
	}
	edited, err := filepath.Abs(output)
	if err != nil {
		return
	}
	if err := config.SaveLastRun(config.LastRun{Original: original, Edited: edited}); err != nil {
		logger.Error("Error saving the last run for gowall compare: ", err)
	}
}

// Exit cli early if conflicting flags are present
func validateFlagsCompatibility(cmd *cobra.Command, args []string) error {
	if len(shared.InputFiles) > 0 && len(shared.InputDir) > 0 {
		return fmt.Errorf("cannot use --batch and --dir flags together, use one or the other")
	}
	if (len(args) == 2 && args[1] == "-") && shared.OutputDestination != "" {
		return fmt.Errorf("cannot use - pseudofile for stdout and --output flag at the same time")
	}
	return nil
}

func validateInput(flags config.GlobalSubCommandFlags, args []string) error {
	if len(args) > 0 || len(flags.InputDir) > 0 || len(flags.InputFiles) > 0 {
		return nil
	}
	return fmt.Errorf("no input was given")
}

// GlobalFlagBuilder provides a fluent API for adding flags to a cobra command.
type GlobalFlagBuilder struct {
	cmd *cobra.Command
}

// addFlags returns a FlagBuilder for chaining flag registration methods.
func addFlags(cmd *cobra.Command) *GlobalFlagBuilder {
	return &GlobalFlagBuilder{cmd: cmd}
}

// WithBatch adds the --batch flag for batch processing individual files.
func (f *GlobalFlagBuilder) WithBatch() *GlobalFlagBuilder {
	f.cmd.PersistentFlags().StringSliceVar(&shared.InputFiles, "batch", nil, "Usage: --batch file1.png,file2.png... Batch process individual files")
	return f
}

// WithDir adds the --dir flag for batch processing an entire directory.
func (f *GlobalFlagBuilder) WithDir() *GlobalFlagBuilder {
	f.cmd.PersistentFlags().StringVar(&shared.InputDir, "dir", "", "Usage --dir [/path/to/dir] Batch process an entire directory")
	return f
}

// WithOutput adds the --output flag to specify the output destination.
func (f *GlobalFlagBuilder) WithOutput() *GlobalFlagBuilder {
	f.cmd.PersistentFlags().StringVar(&shared.OutputDestination, "output", "", "Usage: --output ~/Folder (works on --dir and --batch also) or --output ~/NewDir/img.png")
	return f
}

// WithPreview adds the --preview flag to enable or disable image previewing.
func (f *GlobalFlagBuilder) WithPreview() *GlobalFlagBuilder {
	f.cmd.PersistentFlags().StringVar(&shared.PreviewFlag, "preview", "", "Usage: --preview true/false enables or disables previews (overrides config)")
	return f
}

// WithYes adds the --yes flag to auto-accept confirmation prompts.
func (f *GlobalFlagBuilder) WithYes() *GlobalFlagBuilder {
	f.cmd.PersistentFlags().BoolVar(&shared.Yes, "yes", false, "Automatically answer yes to confirmation prompts")
	return f
}

// addGlobalFlags adds all common global flags to the command.
func addGlobalFlags(cmd *cobra.Command) {
	addFlags(cmd).WithBatch().WithDir().WithOutput().WithPreview().WithYes()
}

// Configure logger, spinner with quiet modes for Unix pipes and redirections and validates flags
func initCli(cmd *cobra.Command, args []string) error {
	logger.SetQuiet(imageio.IsStdoutOutput(shared, args))
	utils.SetSpinnerQuiet(imageio.IsStdoutOutput(shared, args))

	shared.InputFiles = config.ExpandTilde(shared.InputFiles)
	if shared.InputDir != "" {
		shared.InputDir = config.ExpandTilde([]string{shared.InputDir})[0]
	}
	if shared.OutputDestination != "" {
		shared.OutputDestination = config.ExpandTilde([]string{shared.OutputDestination})[0]
	}

	config.GlobalFlags = shared
	return validateFlagsCompatibility(cmd, args)
}

// Initialize default configuration and creates default directories
func initConfig() {
	config.LoadConfig()
	image.LoadCustomThemes()
	utils.NewSpinner(utils.SpinnerConfig())
	defer utils.Spinner.Stop()
}

var rootCmd = &cobra.Command{
	Use:               "gowall",
	Short:             "A tool to convert an img's color shceme ",
	Long:              `Convert an Image's (ex. Wallpaper) color scheme to another ( ex. Catppuccin ) `,
	PersistentPreRunE: initCli,
	Run: func(cmd *cobra.Command, args []string) {
		switch {

		case versionFlag:
			logger.Printf("gowall version: %s\n", config.Version)

		case wallOfTheDayFlag:
			utils.Spinner.Start()
			utils.Spinner.Message("Fetching wallpaper of the day...")
			url, err := api.GetWallpaperOfTheDay()
			utils.HandleError(err, "Could not fetch wallpaper of the day")

			path, err := imageio.SaveUrlAsImg(url)
			utils.HandleError(err)
			utils.Spinner.Stop()
			err = image.OpenImageInViewer(path)
			utils.HandleError(err)

			ok := utils.Confirm("Do you want to download this image?")

			if !ok {
				err = os.Remove(path)
				utils.HandleError(err)
				logger.Print("::Image discarded::")
				return
			}

			logger.Printf("Image saved as %s\n", path)
			return

		default:
			_ = cmd.Usage()
		}
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {

	// Prevents Cobra from printing errors so we can wrap them into our logs
	rootCmd.SilenceErrors = true

	err := rootCmd.Execute()
	if err != nil {
		// os.Exit(1)
		utils.HandleError(err, "Error")
	}
}

func init() {
	cobra.OnInitialize(initConfig)
	rootCmd.Flags().BoolVarP(&versionFlag, "version", "v", false, "show gowall version")
	rootCmd.Flags().BoolVarP(&wallOfTheDayFlag, "wall", "w", false, "fetches the top wallpaper of the day from wallhaven")
}
