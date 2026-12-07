# Development

## How it works

Tailscale implements split DNS on Windows with NRPT rules in the local store, `HKLM\SYSTEM\CurrentControlSet\Services\Dnscache\Parameters\DnsPolicyConfig`.

When the Group Policy key `HKLM\SOFTWARE\Policies\Microsoft\Windows NT\DNSClient\DnsPolicyConfig` exists, Windows reads NRPT rules only from that key and ignores the local store. The key counts as existing even when it is empty, and some domain GPOs create exactly such an empty key. Tailscale 1.104 copies its rules into the Group Policy key only when that key already holds rules from someone else, so on these machines its rules are never used.

To fix this, ts-dns-proxy adds one rule per route to the **Local** Group Policy Object, as registry-based policy:
- It writes through `IGroupPolicyObject` (`OpenLocalMachineGPO`, `GetRegistryKey`, `Save`), then calls `RefreshPolicyEx`.
- The Registry client-side extension applies the rule into the Group Policy key, where the DNS client honors it.
- The rule values are `Version`=2, `Name`, `GenericDNSServers`, `ConfigOptions`=8, `IPSECCARestriction`="" and `Comment`.

Ownership and idempotency:
- Each rule is identified by its `Comment` marker (`managed by ts-dns-proxy`).
- Each rule's subkey name is a name-based GUID derived from the suffix. This keeps `install` idempotent and lets `uninstall` remove only ts-dns-proxy's rules.

Once a rule from ts-dns-proxy exists in the Group Policy key, Tailscale also copies its own rules there.

The `gpedit.msc` Name Resolution Policy page for Local Computer Policy writes to the local store, not to Local GPO registry policy. It is therefore not equivalent to ts-dns-proxy.

## Build and test

```powershell
gofmt -l .
go vet ./...
go test ./...
go build -o ts-dns-proxy.exe ./cmd/ts-dns-proxy
```

The only dependency is `golang.org/x/sys`. The command and the Windows-specific code build only for `GOOS=windows`. The packages `internal/config` and `internal/diag` (except the report) are portable.

## Integration test

`TestApplyIntegration` makes real changes to Local Group Policy:

1. It adds a rule for `ts-dns-proxy-test.invalid` and checks that Windows applies it.
2. It removes the rule again.
3. It verifies that no other Local Group Policy entries changed.
4. Finally it restores any ts-dns-proxy rules that existed before the test.

Run it only on a machine where changing Local Group Policy is acceptable, from an elevated prompt:

```powershell
$env:TSDNSPROXY_INTEGRATION = '1'; go test ./internal/nrpt -run Integration -v
```

## Releases

Versions are git tags in the form `vX.Y.Z`, as Go modules require. Commits follow [Conventional Commits](https://www.conventionalcommits.org/); the next version and the changelog are derived from them with [git-cliff](https://git-cliff.org/) (`cliff.toml`).

To release, run from a clean `main` with `git-cliff` installed (`winget install orhun.git-cliff`):

```powershell
./scripts/release.ps1            # next version from the commits, e.g. feat -> minor, fix -> patch
./scripts/release.ps1 -Version v1.0.0
./scripts/release.ps1 -NoPush    # create the commit and tag locally only
```

The script:
1. runs `go vet` and `go test`;
2. asks for confirmation;
3. writes `CHANGELOG.md`, commits it as `chore(release): vX.Y.Z` and creates an annotated tag;
4. pushes the branch and tag atomically.

Pushing the tag starts `.github/workflows/release.yml`, which:
- generates the release notes with git-cliff;
- builds `windows/amd64` and `windows/arm64` zips with GoReleaser (`.goreleaser.yaml`), stamping the tag into `ts-dns-proxy version`;
- publishes the GitHub release with `checksums.txt`;
- adds build provenance attestations for the zips and the binaries in them.

`.github/workflows/ci.yml` runs vet, tests and a build on Windows, and a gofmt check, for every push to `main` and every pull request.

## Layout

| Path | Contents |
|---|---|
| `cmd/ts-dns-proxy` | CLI: install, uninstall, status, check, diagnose |
| `internal/config` | Loading and validating the JSON configuration |
| `internal/nrpt` | Rule model; Local GPO access through `IGroupPolicyObject`; reading the applied, local and effective NRPT |
| `internal/tailscale` | Locating the Tailscale CLI and reading its status |
| `internal/diag` | Upstream probes, Registry.pol parsing, redaction and the diagnostic report |
