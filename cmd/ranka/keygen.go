package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"ranka/internal/domain/fleet"
	"ranka/internal/infra/keys"
)

func keygenCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "keygen <file>",
		Short: "Write a new private key for a node to a file and print its public key",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			public, err := keys.Generate(args[0])
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), fleet.FormatPublicKey(public))
			return err
		},
	}
}
