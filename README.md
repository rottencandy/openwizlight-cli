# owl

A command-line tool for controlling [WiZ](https://www.wizconnected.com/) smart lights over the local network, on Linux and macOS. It talks to the devices directly, with no cloud account. It is the desktop counterpart of the [OpenWiZLight](https://github.com/rottencandy/openwizlight) Android app.

## Usage

```sh
owl list                        # find devices and show their state
owl rename 1a2b3c desk          # name a device by the last 6 digits of its MAC

owl on desk
owl toggle desk shelf           # several devices at once
owl off --all
owl brightness 40 desk
owl temp 2700 desk
owl color ff8800 desk           # also a name (red) or HUE,SATURATION (30,100)
owl scene tv-time desk          # "owl scenes desk" lists what it supports
owl watch                       # print state changes as they happen
```

A device can be given by name, MAC address, the last 6 digits of the MAC, or IP address. An IP address skips discovery. `list`, `info`, `scenes` and `watch` accept `--json`. Run `owl help` for all commands.

## Signing key

Lights on newer firmware only accept commands signed with your home's key. To get it:

1. In the WiZ app, open **Settings › Security**.
2. Turn on **Allow local**, then tap the button that appears to generate a key.
3. Run `owl key set` and paste the key (32 hex characters), or run `owl key import FILE` on the app's export file.

The key is stored unencrypted in `owl/config.json` under your config directory (`~/.config` on Linux), readable only by you.

## No devices found?

- The computer must be on the same network as the lights, not a guest network, and the lights must already be set up in the WiZ app.
- A firewall must allow incoming UDP on port 38899, and on 38900 for `owl watch`.
- A VPN can send local traffic away from your network. Allow LAN access in its settings, or turn it off.
- Some routers filter broadcasts. Using a light's IP address still works.

## Dux Modular Shell plugin

`dms-plugin/` adds a Lights tab to the [Dux Modular Shell](https://duxlabs.dev/docs/dms/) dash. It needs DMS 2.0 or later, and `owl` on the shell's `PATH`.

```sh
mkdir -p ~/.config/dms/plugins
ln -s "$PWD/dms-plugin" ~/.config/dms/plugins/owlLights
dms ipc call plugin-scan scan
dms ipc call plugins enable owlLights
dms ipc call dash open plugin_owlLights
```

On NixOS, with this flake as the input `owl`, this installs it instead of the link:

```nix
programs.dux-shell.plugins.owlLights.src = "${inputs.owl}/dms-plugin";
```

## Building

You need [Nix](https://nixos.org/) with flakes enabled.

```sh
nix build        # builds result/bin/owl
nix develop      # development shell; "make" lists the targets
```

With Go 1.26 or later, `go build ./cmd/owl` works too.

## Credits

The protocol implementation is based on [pywizlight](https://github.com/sbidy/pywizlight) (MIT, see `LICENSE-pywizlight`). This project is licensed under the GPL-3.0.
