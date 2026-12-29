package cli

import (
	"bufio"
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"strings"

	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

func rename(ctx context.Context, s session, opts options, args []string) error {
	if len(args) != 2 {
		return usageError("rename takes a device and its new name")
	}
	devices, err := s.selectDevices(ctx, opts, args[:1])
	if err != nil {
		return err
	}
	name := strings.TrimSpace(args[1])
	for device, err := range devices {
		if err != nil {
			return err
		}
		for mac, taken := range s.config.Names {
			if strings.EqualFold(taken, name) && mac != device.MAC {
				return fmt.Errorf("%s is already called %q", mac, taken)
			}
		}
		if err := s.Store.SaveConfig(s.config.WithName(device.MAC, name)); err != nil {
			return err
		}
		if name == "" {
			fmt.Fprintf(s.Stdout, "%s: name removed\n", device.MAC)
		} else {
			fmt.Fprintf(s.Stdout, "%s: now called %q\n", device.MAC, name)
		}
	}
	return nil
}

func key(_ context.Context, s session, _ options, args []string) error {
	switch {
	case len(args) == 0:
		status := "no signing key is set"
		if s.config.SigningKey != "" {
			status = "a signing key is set"
		}
		_, err := fmt.Fprintln(s.Stdout, status)
		return err
	case len(args) == 1 && args[0] == "set":
		return s.setKey()
	case len(args) == 2 && args[0] == "import":
		return s.importKey(args[1])
	case len(args) == 1 && args[0] == "clear":
		return s.saveKey("", "signing key removed")
	case args[0] == "set":
		return usageError("the key is read from standard input, to keep it out of your shell history")
	}
	return usageError("unexpected arguments")
}

// setKey reads the key from standard input rather than an argument, which other users could
// see and the shell would record.
func (s session) setKey() error {
	fmt.Fprint(s.Stderr, "Signing key, from the WiZ app under Settings > Security: ")
	line, err := bufio.NewReader(s.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return fmt.Errorf("no key given")
	}
	decoded, err := wiz.ParseKey(line)
	if err != nil {
		return err
	}
	return s.saveKey(hex.EncodeToString(decoded), "signing key saved")
}

func (s session) importKey(file string) error {
	export, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	keys, err := wiz.FindKeys(export)
	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", file, err)
	case len(keys) == 0:
		return fmt.Errorf("%s: no udp_signing_key found", file)
	case len(keys) > 1:
		return fmt.Errorf("%s: contains %d different keys; use \"owl key set\" with the right one", file, len(keys))
	}
	return s.saveKey(keys[0], "signing key saved")
}

func (s session) saveKey(key, done string) error {
	if err := s.Store.SaveConfig(s.config.WithKey(key)); err != nil {
		return err
	}
	_, err := fmt.Fprintln(s.Stdout, done)
	return err
}
