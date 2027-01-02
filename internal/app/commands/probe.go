package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/thedavidweng/tg-drive/internal/service"
)

func NewProbeCmd(rt Runtime) *cobra.Command {
	var profile string
	var recursive, hash bool
	var lossless bool
	c := &cobra.Command{
		Use:   "probe <local...>",
		Short: "Inspect local media files offline and preview Telegram presentation",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r := rt.Renderer()
			report, err := service.ProbeLocal(cmd.Context(), args, service.ProbeOptions{
				Profile:       profile,
				Recursive:     recursive,
				Hash:          hash,
				LosslessPhoto: lossless,
				ConfigPath:    rt.Options().ConfigPath,
			})
			if err != nil {
				return r.Error(err)
			}
			if rt.JSON() {
				return r.Success(report)
			}
			out := cmd.OutOrStdout()
			for i, item := range report.Items {
				if i > 0 {
					_, _ = fmt.Fprintln(out)
				}
				_, _ = fmt.Fprintf(out, "%s\n", item.Source)
				_, _ = fmt.Fprintf(out, "  kind: %s -> deliver as: %s (parts: %d, carrier: %s)\n",
					item.Kind, item.Delivery.As, item.Delivery.PartCount, item.Delivery.Carrier)
				if item.Delivery.As == "video" {
					_, _ = fmt.Fprintf(out, "  streaming: %v\n", item.Delivery.SupportsStreaming)
				}
				if item.Delivery.ThumbSource != "" {
					_, _ = fmt.Fprintf(out, "  thumb: %s (%d B)\n", item.Delivery.ThumbSource, item.Delivery.ThumbBytes)
				}
				if item.Hash != "" {
					_, _ = fmt.Fprintf(out, "  hash: %s\n", item.Hash)
				}
				_, _ = fmt.Fprintf(out, "  caption (%d utf16): %s\n", item.CaptionPreview.UTF16Units, item.CaptionPreview.Visible)
				if item.CaptionPreview.Collapsed != "" {
					_, _ = fmt.Fprintf(out, "  details: %s\n", strings.ReplaceAll(item.CaptionPreview.Collapsed, "\n", " | "))
				}
				for _, h := range item.Hints {
					_, _ = fmt.Fprintf(out, "  hint: %s\n", h)
				}
			}
			return nil
		},
	}
	c.Flags().StringVar(&profile, "profile", "raw", "media profile (raw, books, music, video, photos)")
	c.Flags().BoolVarP(&recursive, "recursive", "r", false, "recursively probe directories")
	c.Flags().BoolVar(&hash, "hash", false, "compute BLAKE3 content hashes")
	c.Flags().BoolVar(&lossless, "lossless", true, "keep photos lossless (set --lossless=false with --profile photos to preview native photo delivery)")
	return c
}
