package main

import (
	"github.com/Grizak/Wick/src/internal/compiler"
	"github.com/spf13/cobra"
)

var lspCmd = &cobra.Command{
	Use:   "lsp",
	Short: "Start the Wick language server (LSP over stdio)",
	Args:  cobra.NoArgs, // important: don't inherit root's MinimumNArgs(1)
	RunE:  compiler.RunLSP,
}

func init() {
	lspCmd.Flags().BoolVar(&stdio, "stdio", false, "Use stdio transport (ignored, always stdio)")
	rootCmd.AddCommand(lspCmd)
}

var stdio bool
