---
name: figma-auto-layout-export
description: >-
  Guides the user step-by-step in Figma (Desktop or Browser) to apply Auto Layout to a
  selected frame and configure a clean scaled PNG or SVG export setting. Use when the
  user wants to organize a frame with Auto Layout and export crisp assets from Figma.
license: Apache-2.0
compatibility: Figma Desktop or modern desktop browser on macOS, Windows, or Linux (read-only guide mode works without Accessibility write)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: design
  tags: "figma,auto-layout,export,png,svg,设计,自动布局,导出"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: Figma
      bundle_ids:
        - com.figma.Desktop
      executables:
        - figma.exe
        - figma-linux
      wm_classes:
        - figma-linux
        - Figma
      title_patterns:
        - "Figma"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  parameters:
    - name: export_scale
      type: enum
      allowed_values: ["1x", "2x", "3x"]
      default: "2x"
      required: false
      secret: false
      description: "Target export resolution multiplier (for example 2x for Retina PNG assets)."
  steps:
    - id: select-target-frame
      title: "Select Target Frame / 选中目标画框"
      instruction: "Click the frame or group of layers on the Figma canvas (or in the left Layers panel) that you want to turn into an Auto Layout container."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        vlm:
          visual_desc: "Main Figma canvas area or left Layers panel where the target frame can be selected"
          zoom_crop_hint: false
        relative_roi:
          x: 0.18
          y: 0.12
          width: 0.58
          height: 0.74
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Select the frame or layers"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Auto layout", "Layout", "自动布局"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.76, y: 0.12, width: 0.24, height: 0.45 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 30000

    - id: apply-auto-layout
      title: "Apply Auto Layout / 添加自动布局"
      instruction: "In the right Design sidebar, click the plus (+) button next to Auto layout (自动布局) or press Shift+A to apply Auto Layout to your selection."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Auto layout", "Add auto layout", "自动布局"]
        vlm:
          visual_desc: "Auto layout section with a plus (+) button in the right Design panel of Figma"
          zoom_crop_hint: true
        relative_roi:
          x: 0.78
          y: 0.16
          width: 0.22
          height: 0.26
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Click + next to Auto layout (Shift+A)"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Padding", "Gap", "Resizing", "Spacing", "间距"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.78, y: 0.16, width: 0.22, height: 0.30 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 30000

    - id: configure-export-settings
      title: "Add & Set Export Scale / 添加并设置导出倍率"
      instruction: "Scroll to the bottom of the right Design panel, click plus (+) next to Export (导出), set scale to {{export_scale}}, and choose PNG or SVG format."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Export", "Add export", "导出"]
        vlm:
          visual_desc: "Export section at the bottom of the right Design sidebar in Figma"
          zoom_crop_hint: true
        relative_roi:
          x: 0.78
          y: 0.66
          width: 0.22
          height: 0.22
      visual_cue:
        kind: step_card
        color: amber
        label: "Step 3: Add Export ({{export_scale}} PNG/SVG)"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["PNG", "SVG", "1x", "2x", "3x", "Preview", "预览"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.78, y: 0.66, width: 0.22, height: 0.28 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 45000

    - id: export-selected-frame
      title: "Export Clean Asset / 执行导出保存"
      instruction: "Check the Export preview (预览) to make sure padding is not clipped, then click the Export button at the bottom-right to save your {{export_scale}} file."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Export", "导出"]
        vlm:
          visual_desc: "Full-width Export button near the bottom of the right Design panel in Figma"
          zoom_crop_hint: true
        relative_roi:
          x: 0.78
          y: 0.80
          width: 0.22
          height: 0.16
      visual_cue:
        kind: callout
        color: green
        label: "Step 4: Click Export to save {{export_scale}} asset"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: window_title_change
            expected_contains: ["Save", "Export", "存储", "保存"]
          - kind: roi_settled
            roi_relative: { x: 0.76, y: 0.68, width: 0.24, height: 0.28 }
            stable_ms: 700
          - kind: manual_confirm
        timeout_ms: 45000
---

# Figma Auto Layout & Export Guide

## Prerequisites
- Open a Figma file in Figma Desktop or a desktop browser where you have edit or export access.

## Steps
1. Select the target frame or group of elements on the canvas.
2. In the right **Design** sidebar, click **+** beside **Auto layout** (or press `Shift+A`) and adjust padding/spacing as needed.
3. Scroll to **Export**, click **+**, choose `{{export_scale}}`, and pick **PNG** (raster) or **SVG** (vector).
4. Verify the preview has clean edges and click **Export** to save the asset to your chosen folder.
