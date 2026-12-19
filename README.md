# nrpt-pin

> [!NOTE]
> This project was developed with AI coding assistants under human direction. Every change was reviewed and tested by the maintainer before release. It still comes without warranty; see [License](#license).

Use Tailscale split DNS on company-managed Windows PCs.

On domain-joined Windows machines, corporate Group Policy can make Windows ignore the DNS rules Tailscale sets up. Private names such as `app.example.com` then fail with "DNS name does not exist", although Tailscale itself can resolve them. nrpt-pin fixes this with one command, without changing your company's policies: it adds the DNS rules to the PC's Local Group Policy, which Windows merges with company policy, instead of to the local rule list that company policy overrides.

## Features

- **Works everywhere on the PC.** Browsers, command-line tools, SSH, mapped drives and other apps resolve your private names, not just one app.
- **Covers whole domains.** One entry covers `example.com` and every name under it. No hosts file entries are needed.
- **Leaves everything else alone.** Company names, internet names and proxy settings resolve exactly as before.
- **No leaks.** While Tailscale is disconnected, private names simply fail. They are never sent to company or public DNS servers.
- **Set and forget.** Nothing runs in the background. Windows applies the setting at every boot, after sleep, after network or VPN changes, and when Tailscale reconnects.
- **Clean removal.** One command removes exactly what nrpt-pin added.

## Do I need this?

You probably do if all of these are true on your PC:

```powershell
tailscale dns query myhost.example.com                        # works
Resolve-DnsName myhost.example.com -Server 100.100.100.100    # works
Resolve-DnsName myhost.example.com                            # fails: DNS name does not exist
Get-DnsClientNrptPolicy -Effective                            # shows nothing
```

Background: [tailscale/tailscale#4607](https://github.com/tailscale/tailscale/issues/4607).

## Requirements

- Windows 10 or 11.
- Administrator rights, to install and uninstall.
- Tailscale with "Use Tailscale DNS" enabled.

## Installation

1. **Get** `nrpt-pin.exe`, either way works:

   - **Download** the zip for your PC (`windows_amd64` for most PCs, `windows_arm64` for ARM devices) from the [latest release](https://github.com/johannes-z/nrpt-pin/releases/latest). The binaries are not code-signed, so Windows SmartScreen or company security software may warn about them. The release page lists checksums, and `gh attestation verify nrpt-pin.exe --repo johannes-z/nrpt-pin` confirms a binary was built from this repository.
   - **Build** it yourself with [Go](https://go.dev/dl/) 1.26 or newer:

     ```powershell
     go install github.com/johannes-z/nrpt-pin/cmd/nrpt-pin@latest
     ```

     This puts `nrpt-pin.exe` in `%USERPROFILE%\go\bin`.

2. **Put it in place.** Create a folder such as `C:\Program Files\nrpt-pin` and copy `nrpt-pin.exe` into it. Copy [`nrpt-pin.example.json`](nrpt-pin.example.json) there as `nrpt-pin.json` and edit it (see [Configuration](#configuration)).

3. **Install.** Open PowerShell as administrator:

   ```powershell
   cd 'C:\Program Files\nrpt-pin'
   .\nrpt-pin.exe check
   .\nrpt-pin.exe install
   ```

   `check` shows whether anything on your PC prevents nrpt-pin from working. `install` applies your configuration and waits until Windows uses it.

4. **Verify:**

   ```powershell
   .\nrpt-pin.exe status
   Resolve-DnsName myhost.example.com
   ```

That's it. You don't need to run nrpt-pin again after a restart; Windows keeps the setting.

If you created hosts file entries as a workaround, you can remove them now. They override DNS, so they would mask changes to your private records.

## Configuration

`nrpt-pin.json` lives next to `nrpt-pin.exe`:

```json
{
  "routes": [{ "suffix": "example.com", "servers": ["100.100.100.100"] }]
}
```

- **`suffix`:** the domain to send to the private DNS server. It covers the domain itself and every name under it (`example.com`, `app.example.com`, `a.b.example.com`), but not look-alikes such as `notexample.com`.
- **`servers`:** IP addresses of the DNS servers for that domain. For Tailscale, use `100.100.100.100`. Tailscale then forwards the query to the nameserver set in your tailnet's DNS settings.
- **Several routes:** you can list more than one. If domains overlap, the more specific one wins.

After editing the file, run `.\nrpt-pin.exe install` again as administrator.

## Usage

| Command                        | What it does                                                                                                                     |
| ------------------------------ | -------------------------------------------------------------------------------------------------------------------------------- |
| `nrpt-pin install`             | Apply the configuration (administrator). Safe to run again.                                                                      |
| `nrpt-pin uninstall`           | Remove everything nrpt-pin added (administrator).                                                                                |
| `nrpt-pin status`              | Show whether each domain is active, whether Tailscale is connected and whether the DNS server answers.                           |
| `nrpt-pin check`               | Check the configuration and whether your PC supports nrpt-pin.                                                                   |
| `nrpt-pin diagnose [host ...]` | Write a troubleshooting report and print where it was saved. Add host names, such as `app.example.com`, to test them end to end. |
| `nrpt-pin version`             | Show the installed version.                                                                                                      |

Options go after the command and before any host names:

- `-config <file>` uses a different configuration file.
- `-v` shows more detail.

Example `status` output:

```text
config:    C:\Program Files\nrpt-pin\nrpt-pin.json (1 routes)
tailscale: 1.104.7-tfb3b9b296-g0651cc45e, Running (connected)

example.com -> 100.100.100.100
  applied:   yes
  effective: yes, via 100.100.100.100
  upstream 100.100.100.100: 192.168.1.10 (36ms)
```

## Uninstallation

Open PowerShell as administrator:

```powershell
cd 'C:\Program Files\nrpt-pin'
.\nrpt-pin.exe uninstall
```

Then delete the `C:\Program Files\nrpt-pin` folder.

Before each change, nrpt-pin saves a copy of the previous settings in `C:\ProgramData\nrpt-pin\backup`. You can delete that folder once you no longer need it.

## Limitations

- **Company policy can block it.** Some organizations turn off local policy settings entirely; `check` reports this. In that case nrpt-pin cannot help.
- **Company rules take priority.** If your company later configures DNS rules for the same domain, those apply instead; `check` warns about such conflicts.
- **Custom secure DNS bypasses it.** A browser set to a specific DNS-over-HTTPS provider (for example Chrome's "Use secure DNS" with a named provider) bypasses Windows' DNS settings, including nrpt-pin's. The default "automatic" mode works.
- **No custom ports.** DNS servers must listen on the standard port 53.
- **Don't use gpedit for this.** The "Name Resolution Policy" page in `gpedit.msc` edits a different store, one Windows ignores on these PCs. Saving there can also rewrite Tailscale's settings. Use `nrpt-pin status` to see what is active.

## Troubleshooting

| Problem                                                     | What to do                                                                                                                                                                                                                     |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `install` says it must run as administrator                 | Right-click PowerShell, choose **Run as administrator**, and try again.                                                                                                                                                        |
| `install` says Group Policy did not apply the rules         | Connect to the company network or VPN if you can, run `gpupdate /target:computer`, then `nrpt-pin status`.                                                                                                                     |
| `status` shows `applied: yes` but `effective: no`           | Run `ipconfig /flushdns`. If that doesn't help, restart the PC.                                                                                                                                                                |
| Private names fail although `status` shows `effective: yes` | Check that Tailscale is connected and that the `upstream` line shows an address.                                                                                                                                               |
| A name resolves to an old or wrong address                  | Look for leftover hosts file entries; `nrpt-pin diagnose <host>` lists them.                                                                                                                                                   |
| Anything else                                               | Run `nrpt-pin diagnose <host>` and attach the report to your support request. Personal details such as your user name, computer name and e-mail address are removed automatically; still, review the report before sharing it. |

## Contributing

See [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) for building, testing and the code layout.

## License

[MIT](LICENSE)
