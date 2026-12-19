---
name: davinci-resolve-subtitle-export
description: >-
  Guides the user step-by-step in DaVinci Resolve to switch to the Deliver page, choose
  the H.264 Master MP4 preset, confirm audio and subtitle track export settings, and add
  the job to the Render Queue. Use when exporting a video with subtitles in DaVinci Resolve.
license: Apache-2.0
compatibility: DaVinci Resolve 18/19+ on macOS, Windows, or Linux (read-only guide mode works without Accessibility write)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: media
  tags: "davinci,resolve,export,mp4,h264,subtitle,srt,达芬奇,字幕,导出"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: DaVinci Resolve
      bundle_ids:
        - com.blackmagic-design.DaVinciResolve
      executables:
        - Resolve.exe
        - resolve
      wm_classes:
        - resolve
        - "DaVinci Resolve"
      title_patterns:
        - "DaVinci Resolve"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: switch-to-deliver-page
      title: "Open Deliver Page / 切换到交付页面"
      instruction: "Click the Deliver (交付) rocket icon tab in the bottom navigation bar to open DaVinci Resolve's export workspace."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "tab"
          name_contains: ["Deliver", "交付"]
        vlm:
          visual_desc: "Deliver rocket-ship tab icon on the right side of the bottom page bar in DaVinci Resolve"
          zoom_crop_hint: true
        relative_roi:
          x: 0.56
          y: 0.91
          width: 0.20
          height: 0.09
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Switch to Deliver page"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Render Settings", "Add to Render Queue", "渲染设置", "添加到渲染队列"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.00, y: 0.08, width: 0.30, height: 0.80 }
            min_delta_ratio: 0.05
          - kind: manual_confirm
        timeout_ms: 30000

    - id: select-h264-master-preset
      title: "Select H.264 Master MP4 / 选择 H.264 MP4 预设"
      instruction: "In the top-left Render Settings (渲染设置) panel, click the H.264 Master preset and verify Format (格式) is set to MP4."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["H.264 Master", "H.264", "MP4"]
        vlm:
          visual_desc: "Horizontal preset bar at the top of the left Render Settings pane showing H.264 Master"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.07
          width: 0.30
          height: 0.36
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Pick H.264 Master (MP4)"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["MP4", "H.264", "Format", "格式"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.00, y: 0.16, width: 0.30, height: 0.30 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 30000

    - id: verify-audio-subtitle-settings
      title: "Check Audio & Subtitles / 核对音频与字幕轨"
      instruction: "In Render Settings, verify Export Audio (导出音频) is checked, then scroll to Subtitle Settings (字幕设置), enable Export Subtitle (导出字幕), and choose Burn into video or As a separate file."
      anchor_strategy:
        ax:
          role: "checkbox"
          name_contains: ["Export Subtitle", "Export Audio", "导出字幕", "导出音频"]
        vlm:
          visual_desc: "Audio and Subtitle Settings checkboxes inside the left Render Settings panel of DaVinci Resolve"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.32
          width: 0.30
          height: 0.48
      visual_cue:
        kind: step_card
        color: purple
        label: "Step 3: Enable Audio & Subtitle export"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.00, y: 0.32, width: 0.30, height: 0.48 }
            min_delta_ratio: 0.02
          - kind: roi_settled
            roi_relative: { x: 0.00, y: 0.32, width: 0.30, height: 0.48 }
            stable_ms: 700
          - kind: manual_confirm
        timeout_ms: 45000

    - id: add-to-render-queue
      title: "Add to Render Queue / 添加到渲染队列"
      instruction: "Confirm your File Name and Location at the top of Render Settings, then click Add to Render Queue (添加到渲染队列) at the bottom-left to stage the export."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Add to Render Queue", "添加到渲染队列"]
        vlm:
          visual_desc: "Add to Render Queue button at the bottom of the left Render Settings pane in DaVinci Resolve"
          zoom_crop_hint: true
        relative_roi:
          x: 0.02
          y: 0.79
          width: 0.28
          height: 0.13
      visual_cue:
        kind: callout
        color: green
        label: "Step 4: Click Add to Render Queue"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Job", "Render All", "Ready to render", "开始渲染"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.72, y: 0.08, width: 0.28, height: 0.55 }
            min_delta_ratio: 0.04
          - kind: manual_confirm
        timeout_ms: 45000
---

# DaVinci Resolve Subtitle Export Guide

## Prerequisites
- Ensure your timeline contains an active, unmuted **Subtitle** track before opening **Deliver**.

## Steps
1. Click the **Deliver** tab (rocket icon) at the bottom of DaVinci Resolve.
2. Under **Render Settings**, select **H.264 Master** and confirm **Format** is `MP4`.
3. Verify **Export Audio** is enabled and turn on **Export Subtitle** (burned in or separate SRT/WebVTT file).
4. Choose your output filename/location and click **Add to Render Queue**.
