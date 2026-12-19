---
name: wordpress-permalink-ssl-check
description: >-
  Guides the user step-by-step in WordPress Admin to flush and verify SEO-friendly
  Permalinks and inspect Site Health HTTPS/SSL status without modifying server credentials.
  Use when the user asks to fix WordPress 404 permalinks or check HTTPS/SSL health.
license: Apache-2.0
compatibility: WordPress 6.x Admin dashboard in any desktop browser on macOS, Windows, or Linux
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: web
  tags: "wordpress,permalink,ssl,https,seo,固定链接,伪静态,证书"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: WordPress Admin
      title_patterns:
        - "WordPress"
        - "Permalink Settings"
        - "Site Health"
        - "固定链接"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: open-settings-menu
      title: "Open Settings Menu / 打开左侧设置菜单"
      instruction: "In the dark left WordPress Admin sidebar, hover or click Settings (设置)."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "link"
          name_contains: ["Settings", "设置"]
        vlm:
          visual_desc: "Settings item near the bottom of the left dark WordPress Admin navigation sidebar"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.45
          width: 0.16
          height: 0.35
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Open Settings in WordPress sidebar"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Permalinks", "固定链接"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.00, y: 0.45, width: 0.25, height: 0.40 }
            min_delta_ratio: 0.03
        timeout_ms: 30000

    - id: open-permalinks-page
      title: "Open Permalinks / 进入固定链接设置"
      instruction: "Click Permalinks (固定链接) under Settings to open URL structure options."
      anchor_strategy:
        ax:
          role: "link"
          name_contains: ["Permalinks", "固定链接"]
        vlm:
          visual_desc: "Permalinks submenu link under Settings in WordPress Admin"
          zoom_crop_hint: true
        relative_roi:
          x: 0.01
          y: 0.50
          width: 0.22
          height: 0.30
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Click Permalinks"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: window_title_change
            expected_contains: ["Permalink Settings", "固定链接"]
          - kind: roi_settled
            roi_relative: { x: 0.16, y: 0.12, width: 0.80, height: 0.75 }
            stable_ms: 600
        timeout_ms: 30000

    - id: verify-post-name-and-save
      title: "Confirm Post Name & Save / 确认文章名并保存"
      instruction: "Verify Post name (/%postname%/) is selected and click Save Changes (保存更改) at the bottom to flush rewrite rules."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Save Changes", "保存更改"]
        vlm:
          visual_desc: "Blue Save Changes submit button at the bottom-left of WordPress Permalink Settings"
        relative_roi:
          x: 0.16
          y: 0.65
          width: 0.35
          height: 0.28
      visual_cue:
        kind: step_card
        color: green
        label: "Step 3: Check Post name and click Save Changes"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Permalink structure updated", "固定链接结构已更新"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.16, y: 0.12, width: 0.78, height: 0.20 }
            min_delta_ratio: 0.02
          - kind: manual_confirm
        timeout_ms: 45000

    - id: verify-https-site-health
      title: "Check HTTPS in Site Health / 核对站点健康 HTTPS"
      instruction: "Open Tools > Site Health (工具 > 站点健康) and verify that your site is using HTTPS with no mixed-content or SSL warnings."
      anchor_strategy:
        ax:
          role: "link"
          name_contains: ["Site Health", "站点健康", "Tools", "工具"]
        vlm:
          visual_desc: "Tools and Site Health link in the left WordPress Admin navigation sidebar"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.38
          width: 0.18
          height: 0.28
      visual_cue:
        kind: callout
        color: amber
        label: "Step 4: Open Tools -> Site Health and check HTTPS"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: window_title_change
            expected_contains: ["Site Health", "站点健康"]
          - kind: manual_confirm
        timeout_ms: 45000
---

# WordPress Permalink & HTTPS/SSL Health Check Guide

## Steps
1. Open **Settings** in the WordPress Admin sidebar.
2. Navigate to **Permalinks**.
3. Ensure **Post name** (`/%postname%/`) is selected and click **Save Changes** to flush rewrite rules.
4. Open **Tools > Site Health** to confirm HTTPS is active and free of SSL warnings.
