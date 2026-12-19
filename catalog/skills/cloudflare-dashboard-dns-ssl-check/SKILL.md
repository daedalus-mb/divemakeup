---
name: cloudflare-dashboard-dns-ssl-check
description: >-
  Guides the user step-by-step in the Cloudflare Dashboard (browser) to verify that
  A/CNAME DNS records are proxied as expected and that SSL/TLS encryption mode is set
  to Full (Strict). Use when auditing Cloudflare DNS and HTTPS configuration.
license: Apache-2.0
compatibility: Cloudflare Dashboard in Chrome, Safari, Edge, Firefox, Brave, or Arc on macOS, Windows, or Linux (read-only guide mode)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: devops
  tags: "cloudflare,dns,ssl,tls,full-strict,proxy,域名,证书"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: Cloudflare Dashboard (Browser)
      bundle_ids:
        - com.google.Chrome
        - com.apple.Safari
        - org.mozilla.firefox
        - com.microsoft.edgemac
        - com.brave.Browser
        - company.thebrowser.Browser
      executables:
        - chrome.exe
        - msedge.exe
        - firefox.exe
        - brave.exe
        - google-chrome
        - firefox
      wm_classes:
        - google-chrome
        - firefox
        - chromium
        - msedge
      title_patterns:
        - "Cloudflare"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: open-dns-records
      title: "Open DNS Records / 打开 DNS 记录页"
      instruction: "In the left Cloudflare zone sidebar, expand DNS and click Records (记录) to view your domain's A, AAAA, and CNAME entries."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "link"
          name_contains: ["Records", "DNS", "记录"]
        vlm:
          visual_desc: "DNS > Records link in the left navigation sidebar of the Cloudflare Dashboard"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.16
          width: 0.22
          height: 0.36
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Open DNS > Records"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Proxy status", "Proxied", "DNS only", "CNAME", "代理状态"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.22, y: 0.18, width: 0.74, height: 0.65 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 30000

    - id: verify-proxied-records
      title: "Verify Proxied A/CNAME Status / 核对代理状态"
      instruction: "Check your web A or CNAME records in the table: orange cloud (Proxied / 已代理) routes traffic through Cloudflare, while grey cloud (DNS only) bypasses the proxy."
      anchor_strategy:
        ax:
          role: "text_field"
          name_contains: ["Proxied", "DNS only", "CNAME", "已代理"]
        vlm:
          visual_desc: "DNS records table showing orange Proxied cloud icons or grey DNS only toggles in Cloudflare"
          zoom_crop_hint: false
        relative_roi:
          x: 0.22
          y: 0.22
          width: 0.74
          height: 0.62
      visual_cue:
        kind: step_card
        color: amber
        label: "Step 2: Check orange Proxied status on A/CNAME"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_settled
            roi_relative: { x: 0.22, y: 0.22, width: 0.74, height: 0.62 }
            stable_ms: 700
          - kind: roi_pixel_delta
            roi_relative: { x: 0.22, y: 0.22, width: 0.74, height: 0.62 }
            min_delta_ratio: 0.02
          - kind: manual_confirm
        timeout_ms: 45000

    - id: open-ssl-tls-overview
      title: "Open SSL/TLS Overview / 打开 SSL/TLS 概述"
      instruction: "Click SSL/TLS in the left sidebar and open Overview (概述) to check how Cloudflare encrypts connections to your origin server."
      anchor_strategy:
        ax:
          role: "link"
          name_contains: ["SSL/TLS", "Overview", "概述"]
        vlm:
          visual_desc: "SSL/TLS menu item and Overview sub-item in the left Cloudflare Dashboard sidebar"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.26
          width: 0.22
          height: 0.36
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 3: Open SSL/TLS > Overview"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Full (strict)", "Full (Strict)", "encryption mode", "加密模式"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.22, y: 0.16, width: 0.74, height: 0.65 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 30000

    - id: confirm-full-strict-mode
      title: "Confirm Full (Strict) Mode / 确认完全（严格）模式"
      instruction: "Confirm the SSL/TLS encryption mode is Full (Strict) / 完全（严格） so Cloudflare validates your origin certificate end-to-end (do not enable Flexible for HTTPS origins)."
      anchor_strategy:
        ax:
          role: "tab"
          name_contains: ["Full (strict)", "Full (Strict)", "完全（严格）"]
        vlm:
          visual_desc: "SSL/TLS encryption mode selector showing the Full (Strict) option in Cloudflare Dashboard"
          zoom_crop_hint: true
        relative_roi:
          x: 0.22
          y: 0.20
          width: 0.74
          height: 0.58
      visual_cue:
        kind: callout
        color: green
        label: "Step 4: Confirm SSL/TLS mode is Full (Strict)"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Full (strict)", "Full (Strict)", "完全（严格）"]
          - kind: roi_settled
            roi_relative: { x: 0.22, y: 0.20, width: 0.74, height: 0.58 }
            stable_ms: 700
          - kind: manual_confirm
        timeout_ms: 45000
---

# Cloudflare Dashboard DNS & SSL/TLS Check Guide

## Safety Note
- This checklist is strictly **read-only (`L0`)**. Avoid exposing account IDs, API tokens, or origin IP addresses when sharing screenshots.

## Steps
1. Open **DNS > Records** for your target domain zone.
2. Verify that web `A` / `CNAME` records show the intended **Proxied** (orange cloud) or **DNS only** (grey cloud) state.
3. Navigate to **SSL/TLS > Overview**.
4. Confirm encryption mode is set to **Full (Strict)** for valid end-to-end TLS with your origin server.
