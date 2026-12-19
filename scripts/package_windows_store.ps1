<#
.SYNOPSIS
    Builds unsigned Microsoft Store MSIX packages (x64 + arm64) and a combined .msixbundle
    for Dive Makeup with -tags=msstore, exact Partner Center identity, non-zero major version
    enforcement, multi-scale Windows 11 assets, strict unpack verification, and a SHA-256 JSON receipt.

.NOTES
    - Store submission packages MUST remain UNSIGNED (Microsoft signs after certification).
    - Enforces Major >= 1 and Revision == 0 (rejects 0.x.y.z fail-closed).
    - NEVER submits or uploads automatically to Partner Center.
#>
[CmdletBinding()]
param(
    [string]$Version = "1.0.0",
    [string[]]$Architectures = @("amd64", "arm64"),
    [string]$OutDir = "dist-msstore",
    [string]$IdentityName = "53660AlanM.DiveMakeup",
    [string]$Publisher = "CN=84AC3716-04E0-4D67-8951-0D3E51674CA0",
    [string]$PublisherDisplayName = "AlanM.",
    [string]$DisplayName = "Dive Makeup",
    [string]$StoreProductId = "9NDRJ6LKX5BK",
    [string]$GoBin = "go",
    [switch]$SkipBundle
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$RootDir = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
Set-Location $RootDir

if ($Version -notmatch '^\d+\.\d+\.\d+$') {
    throw "FAIL: Microsoft Store Version '$Version' must be strict 3-part numeric semver X.Y.Z (e.g. 1.0.0)."
}
$Parts = $Version.Split(".")
$Major = [int]$Parts[0]
$Minor = [int]$Parts[1]
$Patch = [int]$Parts[2]
if ($Major -lt 1) {
    throw "FAIL: Microsoft Store MSIX Major version must be >= 1 (got '$Version' -> '$Major.$Minor.$Patch.0'). Rejecting 0.x.y.z fail-closed."
}
foreach ($n in @($Major, $Minor, $Patch)) {
    if ($n -lt 0 -or $n -gt 65535) {
        throw "FAIL: Version component '$n' out of MSIX uint16 range (0..65535)."
    }
}
$MsixVersion = "$Major.$Minor.$Patch.0"

if ([string]::IsNullOrWhiteSpace($IdentityName) -or [string]::IsNullOrWhiteSpace($Publisher) -or [string]::IsNullOrWhiteSpace($DisplayName) -or [string]::IsNullOrWhiteSpace($PublisherDisplayName)) {
    throw "FAIL: Partner Center IdentityName, Publisher, PublisherDisplayName, and DisplayName must all be non-empty."
}

$env:GOTOOLCHAIN = "local"
if ($env:GOFLAGS -and $env:GOFLAGS.Contains("qa_visible_for_blackbox")) {
    throw "FAIL: qa_visible_for_blackbox build tag is forbidden in Store packages."
}

foreach ($a in $Architectures) {
    if ($a -ne "amd64" -and $a -ne "arm64") {
        throw "FAIL: unsupported architecture '$a' (expected amd64 or arm64)."
    }
}

function Resolve-SdkToolPath([string]$ToolName) {
    $cmd = Get-Command $ToolName -ErrorAction SilentlyContinue
    if ($cmd -and -not [string]::IsNullOrWhiteSpace($cmd.Source)) {
        return $cmd.Source
    }
    $sdkRoot = Join-Path ${env:ProgramFiles(x86)} "Windows Kits\10\bin"
    $candidates = @(
        Get-ChildItem -LiteralPath $sdkRoot -Directory -ErrorAction SilentlyContinue |
            Where-Object { $_.Name -match '^\d+\.\d+\.\d+\.\d+$' } |
            Sort-Object { [version]$_.Name } -Descending |
            ForEach-Object { Join-Path $_.FullName "x64\$ToolName" } |
            Where-Object { Test-Path -LiteralPath $_ }
    )
    if ($candidates.Count -gt 0) {
        return $candidates[0]
    }
    return $null
}

$MakeAppxPath = Resolve-SdkToolPath "makeappx.exe"
if (-not $MakeAppxPath) {
    throw "FAIL: makeappx.exe not found. Install Windows 10/11 SDK."
}
$MakePriPath = Resolve-SdkToolPath "makepri.exe"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$OutAbs = (Resolve-Path -LiteralPath $OutDir).Path

# Ensure multi-scale Windows 11 icons and PE .syso resources are up to date.
$RequiredAssets = @(
    "StoreLogo.png",
    "StoreLogo.scale-100.png", "StoreLogo.scale-125.png", "StoreLogo.scale-150.png", "StoreLogo.scale-200.png", "StoreLogo.scale-400.png",
    "Square44x44Logo.png",
    "Square44x44Logo.scale-100.png", "Square44x44Logo.scale-125.png", "Square44x44Logo.scale-150.png", "Square44x44Logo.scale-200.png", "Square44x44Logo.scale-400.png",
    "Square44x44Logo.targetsize-16.png", "Square44x44Logo.targetsize-24.png", "Square44x44Logo.targetsize-32.png", "Square44x44Logo.targetsize-48.png", "Square44x44Logo.targetsize-256.png",
    "Square44x44Logo.targetsize-16_altform-unplated.png", "Square44x44Logo.targetsize-24_altform-unplated.png", "Square44x44Logo.targetsize-32_altform-unplated.png", "Square44x44Logo.targetsize-48_altform-unplated.png", "Square44x44Logo.targetsize-256_altform-unplated.png",
    "Square44x44Logo.targetsize-16_altform-lightunplated.png", "Square44x44Logo.targetsize-24_altform-lightunplated.png", "Square44x44Logo.targetsize-32_altform-lightunplated.png", "Square44x44Logo.targetsize-48_altform-lightunplated.png", "Square44x44Logo.targetsize-256_altform-lightunplated.png",
    "Square150x150Logo.png",
    "Square150x150Logo.scale-100.png", "Square150x150Logo.scale-125.png", "Square150x150Logo.scale-150.png", "Square150x150Logo.scale-200.png", "Square150x150Logo.scale-400.png",
    "Wide310x150Logo.png",
    "Wide310x150Logo.scale-100.png", "Wide310x150Logo.scale-125.png", "Wide310x150Logo.scale-150.png", "Wide310x150Logo.scale-200.png", "Wide310x150Logo.scale-400.png"
)

$NeedGenIcons = $false
foreach ($a in $RequiredAssets) {
    if (-not (Test-Path (Join-Path "packaging/assets" $a))) { $NeedGenIcons = $true; break }
}
foreach ($arch in $Architectures) {
    foreach ($cmd in @("dive", "dive-launcher", "dive-approval")) {
        if (-not (Test-Path "cmd/$cmd/rsrc_windows_$arch.syso")) { $NeedGenIcons = $true; break }
    }
}
if ($NeedGenIcons) {
    Write-Host "  -> Regenerating Windows 11 multi-scale/unplated icons and PE resources via scripts/gen_icons.go"
    & $GoBin run ./scripts/gen_icons.go
    if ($LASTEXITCODE -ne 0) { throw "gen_icons.go failed" }
}

foreach ($reqDoc in @("packaging/PRIVACY.txt", "LICENSE", "THIRD_PARTY_NOTICES.md", "packaging/windows/AppxManifest.store.xml.tmpl")) {
    if (-not (Test-Path -LiteralPath $reqDoc)) {
        throw "FAIL: required Store staging file missing: $reqDoc"
    }
}

$WorkDir = Join-Path ([System.IO.Path]::GetTempPath()) ("dv-msstore-" + [System.Guid]::NewGuid().ToString("N"))
$BundleInputDir = Join-Path $WorkDir "bundle-input"
New-Item -ItemType Directory -Force -Path $BundleInputDir | Out-Null

$AllBins = @("dive", "dive-approval", "dive-launcher", "dive-broker", "dive-supervisor", "dive-runtime", "dive-mcp")
$GuiBins = @("dive", "dive-approval", "dive-launcher")
$CliBins = @("dive-broker", "dive-supervisor", "dive-runtime", "dive-mcp")

$AllowedRootFiles = @(
    "AppxManifest.xml",
    "AppxBlockMap.xml",
    "[Content_Types].xml",
    "PRIVACY.txt",
    "LICENSE",
    "THIRD_PARTY_NOTICES.md",
    "resources.pri",
    "dive.exe",
    "dive-approval.exe",
    "dive-launcher.exe",
    "dive-broker.exe",
    "dive-supervisor.exe",
    "dive-runtime.exe",
    "dive-mcp.exe"
)

$ReceiptPackages = New-Object System.Collections.Generic.List[object]
$Artifacts = New-Object System.Collections.Generic.List[string]

try {
    Write-Host "=== Packaging Dive Makeup Microsoft Store $Version (MSIX=$MsixVersion, -tags=msstore, UNSIGNED) ==="

    foreach ($arch in $Architectures) {
        $MsixArch = if ($arch -eq "arm64") { "arm64" } else { "x64" }
        $StageDir = Join-Path $WorkDir "stage-$MsixArch"
        $AssetsDir = Join-Path $StageDir "Assets"
        New-Item -ItemType Directory -Force -Path $AssetsDir | Out-Null

        # Stage multi-scale + unplated Windows 11 PNG assets.
        foreach ($asset in $RequiredAssets) {
            Copy-Item (Join-Path "packaging/assets" $asset) (Join-Path $AssetsDir $asset) -Force
        }

        # Stage offline compliance documents (no README.md, no debug symbols, no dev configs).
        Copy-Item "packaging/PRIVACY.txt" (Join-Path $StageDir "PRIVACY.txt") -Force
        Copy-Item "LICENSE" (Join-Path $StageDir "LICENSE") -Force
        Copy-Item "THIRD_PARTY_NOTICES.md" (Join-Path $StageDir "THIRD_PARTY_NOTICES.md") -Force

        # Render AppxManifest.xml via XML DOM preserving all namespaces.
        [xml]$ManifestXml = Get-Content -Raw "packaging/windows/AppxManifest.store.xml.tmpl"
        $nsMgr = New-Object System.Xml.XmlNamespaceManager($ManifestXml.NameTable)
        $nsMgr.AddNamespace("m", "http://schemas.microsoft.com/appx/manifest/foundation/windows10")
        $nsMgr.AddNamespace("uap", "http://schemas.microsoft.com/appx/manifest/uap/windows10")

        $identNode = $ManifestXml.SelectSingleNode("/m:Package/m:Identity", $nsMgr)
        $propDisplay = $ManifestXml.SelectSingleNode("/m:Package/m:Properties/m:DisplayName", $nsMgr)
        $propPubDisplay = $ManifestXml.SelectSingleNode("/m:Package/m:Properties/m:PublisherDisplayName", $nsMgr)
        $visNode = $ManifestXml.SelectSingleNode("/m:Package/m:Applications/m:Application/uap:VisualElements", $nsMgr)
        if (-not $identNode -or -not $propDisplay -or -not $propPubDisplay -or -not $visNode) {
            throw "FAIL: AppxManifest.store.xml.tmpl missing required Identity/Properties/VisualElements nodes."
        }
        $identNode.SetAttribute("Name", $IdentityName)
        $identNode.SetAttribute("Publisher", $Publisher)
        $identNode.SetAttribute("Version", $MsixVersion)
        $identNode.SetAttribute("ProcessorArchitecture", $MsixArch)
        $propDisplay.InnerText = $DisplayName
        $propPubDisplay.InnerText = $PublisherDisplayName
        $visNode.SetAttribute("DisplayName", $DisplayName)

        $ManifestPath = Join-Path $StageDir "AppxManifest.xml"
        $ManifestXml.Save($ManifestPath)

        # Build all 7 production binaries with -tags=msstore and CGO_ENABLED=0.
        $env:CGO_ENABLED = "0"
        $env:GOOS = "windows"
        $env:GOARCH = $arch

        $GuiLdFlags = "-s -w -H=windowsgui -X github.com/web-casa/divemakeup/internal/launcher.Version=$Version -X github.com/web-casa/divemakeup/internal/ui.AppVersion=$Version"
        $CliLdFlags = "-s -w -X github.com/web-casa/divemakeup/internal/launcher.Version=$Version -X github.com/web-casa/divemakeup/internal/ui.AppVersion=$Version"

        $BuiltExeHashes = @{}
        foreach ($bin in $GuiBins) {
            Write-Host "  -> building ./cmd/$bin (windows/$arch, -tags=msstore, windowsgui)"
            $outExe = Join-Path $StageDir "$bin.exe"
            & $GoBin build -trimpath -tags="msstore" -ldflags="$GuiLdFlags" -o $outExe "./cmd/$bin"
            if ($LASTEXITCODE -ne 0) { throw "build $bin ($arch) failed" }
            $BuiltExeHashes["$bin.exe"] = (Get-FileHash -Algorithm SHA256 -Path $outExe).Hash.ToLowerInvariant()
        }
        foreach ($bin in $CliBins) {
            Write-Host "  -> building ./cmd/$bin (windows/$arch, -tags=msstore)"
            $outExe = Join-Path $StageDir "$bin.exe"
            & $GoBin build -trimpath -tags="msstore" -ldflags="$CliLdFlags" -o $outExe "./cmd/$bin"
            if ($LASTEXITCODE -ne 0) { throw "build $bin ($arch) failed" }
            $BuiltExeHashes["$bin.exe"] = (Get-FileHash -Algorithm SHA256 -Path $outExe).Hash.ToLowerInvariant()
        }

        # Generate resources.pri via makepri.exe when available so Windows 11 MRT resolves multi-scale & unplated icons.
        # Write PRI output outside $StageDir and strip autoResourcePackage splitting to produce a clean unified resources.pri.
        if ($MakePriPath) {
            $PriCfg = Join-Path $WorkDir "priconfig-$MsixArch.xml"
            $PriOutDir = Join-Path $WorkDir "pri-out-$MsixArch"
            New-Item -ItemType Directory -Force -Path $PriOutDir | Out-Null
            $PriOut = Join-Path $PriOutDir "resources.pri"
            & $MakePriPath createconfig /cf $PriCfg /dq "en-US" /pv 10.0.0 /o | Out-Host
            if ($LASTEXITCODE -ne 0) { throw "makepri createconfig failed" }
            [xml]$PriXml = Get-Content -Raw $PriCfg
            foreach ($n in @($PriXml.SelectNodes("//packaging/autoResourcePackage"))) {
                if ($null -ne $n -and $null -ne $n.ParentNode) {
                    $null = $n.ParentNode.RemoveChild($n)
                }
            }
            foreach ($p in @($PriXml.SelectNodes("//packaging"))) {
                if ($null -ne $p -and -not $p.HasChildNodes -and $null -ne $p.ParentNode) {
                    $null = $p.ParentNode.RemoveChild($p)
                }
            }
            $PriXml.Save($PriCfg)
            & $MakePriPath new /pr $StageDir /cf $PriCfg /mn $ManifestPath /of $PriOut /o | Out-Host
            if ($LASTEXITCODE -ne 0) { throw "makepri new failed" }
            Get-ChildItem -LiteralPath $PriOutDir -Filter "resources*.pri" -File | ForEach-Object {
                Copy-Item -LiteralPath $_.FullName -Destination (Join-Path $StageDir $_.Name) -Force
            }
        }

        $MsixName = "DiveMakeup-Store-$Version-$MsixArch-unsigned.msix"
        $MsixPath = Join-Path $OutAbs $MsixName
        if (Test-Path -LiteralPath $MsixPath) { Remove-Item -LiteralPath $MsixPath -Force }

        & $MakeAppxPath pack /d $StageDir /p $MsixPath /o | Out-Host
        if ($LASTEXITCODE -ne 0) { throw "makeappx pack failed for $MsixArch" }

        # Mandatory unpack & fail-closed verification (identity, version, unsigned status, file allowlist, EXE SHA-256).
        $Sig = Get-AuthenticodeSignature -LiteralPath $MsixPath
        if ($Sig.Status -ne "NotSigned") {
            throw "FAIL: Microsoft Store MSIX MUST be unsigned, got signature status '$($Sig.Status)'"
        }

        $VerifyDir = Join-Path $WorkDir "verify-$MsixArch"
        New-Item -ItemType Directory -Force -Path $VerifyDir | Out-Null
        & $MakeAppxPath unpack /p $MsixPath /d $VerifyDir /o | Out-Host
        if ($LASTEXITCODE -ne 0) { throw "makeappx unpack verification failed for $MsixArch" }

        [xml]$UnpackedManifest = Get-Content -Raw (Join-Path $VerifyDir "AppxManifest.xml")
        $uNs = New-Object System.Xml.XmlNamespaceManager($UnpackedManifest.NameTable)
        $uNs.AddNamespace("f", "http://schemas.microsoft.com/appx/manifest/foundation/windows10")
        $uNs.AddNamespace("uap", "http://schemas.microsoft.com/appx/manifest/uap/windows10")
        $uNs.AddNamespace("uap10", "http://schemas.microsoft.com/appx/manifest/uap/windows10/10")

        $uIdent = $UnpackedManifest.SelectSingleNode("/f:Package/f:Identity", $uNs)
        $uProps = $UnpackedManifest.SelectSingleNode("/f:Package/f:Properties", $uNs)
        $uApp = $UnpackedManifest.SelectSingleNode("/f:Package/f:Applications/f:Application", $uNs)
        $uVis = $UnpackedManifest.SelectSingleNode("/f:Package/f:Applications/f:Application/uap:VisualElements", $uNs)
        if ($uIdent.Name -ne $IdentityName -or $uIdent.Publisher -ne $Publisher -or $uIdent.Version -ne $MsixVersion -or $uIdent.ProcessorArchitecture -ne $MsixArch) {
            throw "FAIL: unpacked manifest Identity mismatch for $MsixArch"
        }
        if ([string]$uProps.DisplayName -ne $DisplayName -or [string]$uProps.PublisherDisplayName -ne $PublisherDisplayName -or [string]$uVis.DisplayName -ne $DisplayName) {
            throw "FAIL: unpacked manifest DisplayName/PublisherDisplayName mismatch for $MsixArch"
        }

        # Verify unpacked file allowlist (no README.md, no .pdb, no secrets, no unexpected files).
        $UnpackedFiles = Get-ChildItem -LiteralPath $VerifyDir -Recurse -File
        foreach ($f in $UnpackedFiles) {
            $rel = $f.FullName.Substring($VerifyDir.Length + 1).Replace("\", "/")
            if ($rel.StartsWith("Assets/")) {
                $assetBase = $rel.Substring("Assets/".Length)
                if ($RequiredAssets -notcontains $assetBase) {
                    throw "FAIL: unexpected asset inside MSIX: $rel"
                }
            } elseif ($AllowedRootFiles -notcontains $rel -and $rel -notmatch '^resources\.scale-\d+\.pri$') {
                throw "FAIL: unexpected file outside allowlist inside MSIX: $rel"
            }
        }

        # Verify every unpacked EXE SHA-256 matches built binary SHA-256.
        foreach ($bin in $AllBins) {
            $exeFile = "$bin.exe"
            $unpackedExe = Join-Path $VerifyDir $exeFile
            if (-not (Test-Path -LiteralPath $unpackedExe)) {
                throw "FAIL: missing unpacked executable $exeFile in $MsixName"
            }
            $h = (Get-FileHash -Algorithm SHA256 -Path $unpackedExe).Hash.ToLowerInvariant()
            if ($h -ne $BuiltExeHashes[$exeFile]) {
                throw "FAIL: SHA-256 mismatch for unpacked $exeFile"
            }
        }

        $MsixSha = (Get-FileHash -Algorithm SHA256 -Path $MsixPath).Hash.ToLowerInvariant()
        Copy-Item -LiteralPath $MsixPath -Destination (Join-Path $BundleInputDir $MsixName) -Force
        $Artifacts.Add($MsixName)
        $ReceiptPackages.Add([pscustomobject]@{
            file = $MsixName
            architecture = $MsixArch
            sha256 = $MsixSha
            bytes = (Get-Item -LiteralPath $MsixPath).Length
            signatureStatus = [string]$Sig.Status
            runtimeBehavior = [string]$uApp.RuntimeBehavior
            trustLevel = [string]$uApp.TrustLevel
            executablesSha256 = $BuiltExeHashes
        })
        Write-Host "  -> Verified unsigned MSIX: $MsixPath (SHA-256: $MsixSha)"
    }

    $BundleInfo = $null
    if (-not $SkipBundle -and $Architectures.Count -gt 1) {
        $BundleName = "DiveMakeup-Store-$Version-unsigned.msixbundle"
        $BundlePath = Join-Path $OutAbs $BundleName
        if (Test-Path -LiteralPath $BundlePath) { Remove-Item -LiteralPath $BundlePath -Force }
        & $MakeAppxPath bundle /bv $MsixVersion /d $BundleInputDir /p $BundlePath /o | Out-Host
        if ($LASTEXITCODE -ne 0) { throw "makeappx bundle failed" }

        $BundleSig = Get-AuthenticodeSignature -LiteralPath $BundlePath
        if ($BundleSig.Status -ne "NotSigned") {
            throw "FAIL: Microsoft Store .msixbundle MUST be unsigned, got '$($BundleSig.Status)'"
        }
        $BundleSha = (Get-FileHash -Algorithm SHA256 -Path $BundlePath).Hash.ToLowerInvariant()
        $Artifacts.Add($BundleName)
        $BundleInfo = [pscustomobject]@{
            file = $BundleName
            version = $MsixVersion
            sha256 = $BundleSha
            bytes = (Get-Item -LiteralPath $BundlePath).Length
            signatureStatus = [string]$BundleSig.Status
        }
        Write-Host "  -> Verified unsigned MSIXBUNDLE: $BundlePath (SHA-256: $BundleSha)"
    }

    # Emit SHA256SUMS & JSON receipt.
    $SumLines = New-Object System.Collections.Generic.List[string]
    foreach ($art in $Artifacts) {
        $h = (Get-FileHash -Algorithm SHA256 -Path (Join-Path $OutAbs $art)).Hash.ToLowerInvariant()
        $SumLines.Add("$h  $art")
    }
    $SumPath = Join-Path $OutAbs "SHA256SUMS-msstore.txt"
    Set-Content -Path $SumPath -Value $SumLines -Encoding Ascii

    $Receipt = [pscustomobject]@{
        channel = "msstore"
        storeProductId = $StoreProductId
        identityName = $IdentityName
        publisher = $Publisher
        publisherDisplayName = $PublisherDisplayName
        displayName = $DisplayName
        appVersion = $Version
        msixVersion = $MsixVersion
        buildTags = "msstore"
        unsignedForStoreSubmission = $true
        packages = @($ReceiptPackages)
        bundle = $BundleInfo
    }
    $ReceiptPath = Join-Path $OutAbs "DiveMakeup-Store-$Version-receipt.json"
    ConvertTo-Json -InputObject $Receipt -Depth 8 | Set-Content -Path $ReceiptPath -Encoding UTF8
    Write-Host "  -> Wrote receipt $ReceiptPath"
    Write-Host "  -> Wrote checksums $SumPath"
} finally {
    if (Test-Path -LiteralPath $WorkDir) {
        Remove-Item -Recurse -Force -LiteralPath $WorkDir -ErrorAction SilentlyContinue
    }
}
