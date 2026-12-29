package cli

import (
	"errors"
	"fmt"
	"io"

	"moshpit/internal/uiconfig"
)

func runUI(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := io.WriteString(out, uiconfig.Guide)
		return err
	}
	usage := errors.New("usage: pit ui [show | example | check [FILE|-] | preview FILE|- | reset | revert]")
	if len(args) > 2 || len(args) == 2 && args[0] != "check" && args[0] != "preview" {
		return usage
	}
	if args[0] == "example" {
		_, err := io.WriteString(out, uiconfig.Example)
		return err
	}
	path, err := uiconfig.Path()
	if err != nil {
		return err
	}
	var data []byte
	switch args[0] {
	case "revert":
		if err := uiconfig.Revert(path); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, "Reverted UI preview.")
		return err
	case "reset":
		data = []byte("{}\n")
	case "show":
		data, err = uiconfig.Saved(path)
		if err != nil {
			return err
		}
		_, err = out.Write(data)
		return err
	case "check", "preview":
		switch {
		case len(args) == 1:
			if args[0] != "check" {
				return usage
			}
			data, err = uiconfig.Saved(path)
		case args[1] == "-":
			data, err = uiconfig.Read(in)
		default:
			data, err = uiconfig.ReadFile(args[1])
		}
		if err != nil {
			return err
		}
		if args[0] == "check" {
			if _, err := uiconfig.Parse(data, uiconfig.Palette{}); err != nil {
				return err
			}
			_, err = fmt.Fprintln(out, "Valid UI configuration.")
			return err
		}
	default:
		return usage
	}
	if err := uiconfig.Preview(path, data); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Preview ready. Open pit and choose Keep (Ctrl+G) or Revert (Ctrl+R).")
	return err
}
