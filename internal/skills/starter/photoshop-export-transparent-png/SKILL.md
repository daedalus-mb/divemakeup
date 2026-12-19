---
name: photoshop-export-transparent-png
description: >-
  Guides the user step-by-step to export the active Adobe Photoshop document as a
  transparent PNG via Export As, verifying PNG format, alpha transparency, and scale
  settings before saving. Use when the user asks to export a transparent PNG in Photoshop.
license: Apache-2.0
compatibility: Adobe Photoshop 2024+ on macOS or Windows (read-only guide mode works without Accessibility write)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: design
  tags: "photoshop,png,export,transparency,透明,导出"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
  apps:
    - display_name: Adobe Photoshop
      bundle_ids:
        - com.adobe.Photoshop
      executables:
        - photoshop.exe
      wm_classes:
        - photoshop
      title_patterns:
        - "Adobe Photoshop"
      version_range: ">=25.0.0 <28.0.0"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  parameters:
    - name: scale_factor
      type: enum
      allowed_values: ["1x", "2x", "3x"]
      default: "1x"
      required: false
      secret: false
      description: "Target export scale multiplier."
  steps:
    - id: open-file-menu
      title: "Open File Menu / 打开文件菜单"
      instruction: "Click File (文件) in the top-left menu bar to access export options."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "menu_item"
          name_contains: ["File", "文件"]
        vlm:
          visual_desc: "Top menu bar item labeled File or 文件 at the top-left of Adobe Photoshop"
          zoom_crop_hint: true
        relative_roi:
          x: 0.01
          y: 0.00
          width: 0.07
          height: 0.04
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Open File menu"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Export", "导出"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.01, y: 0.03, width: 0.22, height: 0.45 }
            min_delta_ratio: 0.04
        timeout_ms: 30000

    - id: choose-export-as
      title: "Choose Export As... / 选择导出为"
      instruction: "Hover over Export (导出) in the dropdown and click Export As... (导出为...)."
      anchor_strategy:
        ax:
          role: "menu_item"
          name_contains: ["Export As", "导出为"]
        vlm:
          visual_desc: "Menu item Export As... inside the Export submenu"
          zoom_crop_hint: true
        relative_roi:
          x: 0.02
          y: 0.18
          width: 0.25
          height: 0.35
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Click Export As..."
      postcondition_verify:
        mode: any_of
        checks:
          - kind: window_title_change
            expected_contains: ["Export As", "导出为"]
          - kind: roi_settled
            roi_relative: { x: 0.15, y: 0.10, width: 0.70, height: 0.75 }
            stable_ms: 600
        timeout_ms: 30000

    - id: confirm-png-transparency
      title: "Verify PNG & Transparency / 确认 PNG 与透明通道"
      instruction: "In File Settings on the right panel, set Format to PNG, check Transparency (透明度), and set Scale to {{scale_factor}}."
      anchor_strategy:
        ax:
          role: "checkbox"
          name_contains: ["Transparency", "透明度"]
        vlm:
          visual_desc: "Transparency checkbox under File Settings on the right side of the Export As dialog"
          zoom_crop_hint: true
        relative_roi:
          x: 0.72
          y: 0.15
          width: 0.25
          height: 0.30
      visual_cue:
        kind: step_card
        color: green
        label: "Step 3: Enable PNG Transparency ({{scale_factor}})"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.72, y: 0.15, width: 0.25, height: 0.30 }
            min_delta_ratio: 0.02
          - kind: manual_confirm
        timeout_ms: 45000

    - id: click-export-save
      title: "Export & Save File / 完成导出保存"
      instruction: "Click the Export (导出) button at the bottom-right and choose your output folder and filename in the OS save dialog."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Export", "导出"]
        vlm:
          visual_desc: "Primary blue Export button at the bottom-right corner of the Export As dialog"
        relative_roi:
          x: 0.80
          y: 0.88
          width: 0.18
          height: 0.10
      visual_cue:
        kind: callout
        color: amber
        label: "Step 4: Click Export and confirm save path"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: window_title_change
            expected_contains: ["Save", "存储", "保存"]
          - kind: manual_confirm
        timeout_ms: 45000
---

# Photoshop Export Transparent PNG Guide

## Prerequisites
- Ensure the canvas has a transparent background (hide or unlock the white `Background` layer if present).

## Steps
1. Open the **File** menu in the top-left menu bar.
2. Select **Export > Export As...**.
3. Set **Format** to `PNG`, enable **Transparency**, and pick `{{scale_factor}}` scale.
4. Click **Export** and choose your save destination directly in the system save dialog.
