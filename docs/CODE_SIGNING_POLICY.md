# Code Signing Policy — Dive Makeup

> **Current Status (v0.4.1)**:
> - **macOS**: Release builds (`v0.2.2+`) are signed with an **Apple Developer ID Application** certificate (Hardened Runtime), notarized via Apple Notary Service, and stapled in GitHub Actions.
> - **Windows**: Dive Makeup is licensed under **`MIT + NO CLAUDE License (MITNC-1.0)`** (`LicenseRef-MITNC-1.0`, **Source-Available** — **not** OSI-approved open source). Because SignPath Foundation free open-source signing requires an OSI-approved license, future Windows binary signing will use a **commercial/organization Authenticode certificate** or **Microsoft Store signing**. **Current Windows `.msix` and `-portable.zip` releases remain unsigned; always verify release checksums against `SHA256SUMS.txt`.**

---

## 1. Purpose & Scope

This policy governs code signing for official release binaries of **Dive Makeup** (`github.com/web-casa/divemakeup`), a 100% clean-room **`MITNC-1.0` (`LicenseRef-MITNC-1.0`, Source-Available)** cross-platform real-time AI visual desktop tutor and controllable Computer Use companion written in pure Go (`CGO_ENABLED=0`). (Historical releases `v0.2.0`–`v0.7.6` remain under their original Apache-2.0 license.)

Because `MITNC-1.0` is source-available rather than OSI-approved open source, Dive Makeup does **not** claim eligibility for free open-source signing programs such as SignPath Foundation. Future Windows Authenticode signing will use either a commercial/organization Authenticode certificate or Microsoft Store signing after certification.

---

## 2. Project Team Roles

| Role | Responsibility | Authorization |
| :--- | :--- | :--- |
| **Committers** | Author code, tests, documentation, and pull requests on `github.com/web-casa/divemakeup`. | Pull request submission; direct merges to `main` are gated by CI (`ci.yml` + `scripts/check_gates.sh`). |
| **Reviewers** | Review pull requests, verify security isolation gates (Zero-MyGo, ADR-0002/0004/0005/0006, AST Gates 2b–2e, S01–S32), and confirm third-party license compliance (`MIT`/`BSD`/`ISC`/`Apache-2.0` only). | Maintainers of the `web-casa/divemakeup` repository. |
| **Approvers** | Trigger official tagged releases (`refs/tags/v*`) and approve release signing jobs. | Repository owners (`web-casa` maintainers) with hardware/2FA-protected GitHub and signing-credential accounts. |

---

## 3. Build Provenance & Security Controls

1. **Public Automated Builds Only**: Official release artifacts are built exclusively on GitHub-hosted runners via [`.github/workflows/release.yml`](../.github/workflows/release.yml) from signed/verified Git tags (`v*`) on the public repository `github.com/web-casa/divemakeup`.
2. **Mandatory Pre-Packaging Security Gates**: Before any platform package is built or signed, the `verify-gates` job runs `./scripts/check_gates.sh` and `./scripts/check_third_party_licenses.sh`, enforcing:
   - Exact Go toolchain pinning (`Go 1.27.5`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0` across all 6 release targets);
   - Zero-MyGo core isolation and M1 read-only AST allowlists (Gates 1, 2a–2e, 3);
   - Full unit tests, `-race` detector (`CGO_ENABLED=1 go test -race ./...`), `go vet`, and S01–S32 adversarial security matrix;
   - Permissive open-source dependency license audit (`THIRD_PARTY_NOTICES.md`).
3. **Artifact Integrity (`SHA256SUMS.txt`)**: Any signing step (macOS Developer ID, commercial/organization Windows Authenticode PFX, or Microsoft Store signing) runs strictly **before** `SHA256SUMS.txt` generation and GitHub Release publication so published hashes always match the final downloadable binaries.

---

## 4. Privacy Policy

Dive Makeup is a **local-first, zero-telemetry** source-available (`MITNC-1.0`) desktop application:

- **No Background Telemetry**: Dive Makeup does **not** send analytics, crash reports, usage telemetry, screenshots, audio, or API keys to Dive Makeup maintainers or any third-party analytics service.
- **User-Controlled Model Connections (BYOK)**: Screen frames, accessibility metadata, and audio are transmitted **only** to the model provider endpoint explicitly configured and authorized by the user (or stay 100% offline in Offline Practice / Local Ollama modes).
- **Privacy Hard Floors**: Password managers, OS authentication dialogs, SecureInput fields, lock screens, and protected terminals are automatically excluded or paused before capture or upload.
- **Strictly Opt-In Update Checks**: Release update checks (`--check-update` or the About tab's **Check for Updates** button) contact only the fixed official endpoint `https://api.github.com/repos/web-casa/divemakeup/releases/latest` on explicit user action and send zero personal or device identifiers.
- **Zero Plaintext Credential Storage**: API keys are stored via OS keychains / memory-zeroed buffers and redacted from all logs, diagnostics, and visual reports.

---

## 5. Verifying Official Releases

Verify any downloaded release archive against `SHA256SUMS.txt` published on the corresponding [GitHub Release](https://github.com/web-casa/divemakeup/releases):

```bash
# macOS / Linux
sha256sum -c SHA256SUMS.txt --ignore-missing

# Windows (PowerShell)
Get-FileHash .\DiveMakeup-*-windows-amd64-portable.zip -Algorithm SHA256
```

To verify macOS Gatekeeper notarization locally:

```bash
codesign --verify --deep --strict --verbose=2 "/Applications/Dive Makeup.app"
spctl -a -vv "/Applications/Dive Makeup.app"
```

---

## 6. Vulnerability & Abuse Reporting

If you suspect a compromised release artifact, signing irregularity, or security vulnerability, please open a private security advisory on `github.com/web-casa/divemakeup` or contact the maintainers via [https://dive.makeup](https://dive.makeup).
