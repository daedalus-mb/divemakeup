---
name: blender-bevel-modifier-render
description: >-
  Guides the user step-by-step in Blender to add a Bevel modifier to the selected mesh,
  tune bevel segments for smooth specular edges, and trigger a preview camera render. Use
  when the user asks how to bevel edges with a modifier and render in Blender.
license: Apache-2.0
compatibility: Blender 3.6 / 4.x on macOS, Windows, or Linux (uses 2x zoom crop for dense icon sidebars)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: 3d
  tags: "blender,bevel,modifier,render,3d,倒角,修改器,渲染"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: Blender
      bundle_ids:
        - org.blenderfoundation.blender
      executables:
        - blender.exe
        - blender
      wm_classes:
        - blender
      title_patterns:
        - "Blender"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  parameters:
    - name: bevel_segments
      type: enum
      allowed_values: ["2", "3", "4"]
      default: "3"
      required: false
      secret: false
      description: "Number of bevel subdivision segments."
  steps:
    - id: open-modifiers-tab
      title: "Open Modifiers Tab / 打开修改器面板"
      instruction: "Select your target mesh in the 3D Viewport, then click the blue wrench Modifiers icon on the vertical Properties strip."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "tab"
          name_contains: ["Modifiers", "修改器"]
        vlm:
          visual_desc: "Blue wrench Modifiers tab icon in Blender's right-hand Properties vertical icon strip"
          zoom_crop_hint: true
        relative_roi:
          x: 0.72
          y: 0.42
          width: 0.05
          height: 0.35
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Click the Wrench (Modifiers) icon"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Add Modifier", "添加修改器"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.75, y: 0.42, width: 0.24, height: 0.48 }
            min_delta_ratio: 0.03
        timeout_ms: 30000

    - id: add-bevel-modifier
      title: "Add Bevel Modifier / 添加倒角修改器"
      instruction: "Click Add Modifier (添加修改器) > Generate > Bevel (倒角)."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Add Modifier", "添加修改器"]
        vlm:
          visual_desc: "Add Modifier button inside Blender's Modifiers Properties panel"
          zoom_crop_hint: true
        relative_roi:
          x: 0.76
          y: 0.44
          width: 0.22
          height: 0.14
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Add Modifier -> Generate -> Bevel"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Bevel", "倒角"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.76, y: 0.48, width: 0.23, height: 0.35 }
            min_delta_ratio: 0.04
        timeout_ms: 30000

    - id: adjust-bevel-segments
      title: "Tune Bevel Segments / 调整倒角段数"
      instruction: "In the Bevel card, set Segments (段数) to {{bevel_segments}} and inspect the softened edges in the 3D Viewport."
      anchor_strategy:
        ax:
          role: "text_field"
          name_contains: ["Segments", "段数"]
        vlm:
          visual_desc: "Segments numeric slider inside the Bevel modifier panel on the right"
          zoom_crop_hint: true
        relative_roi:
          x: 0.76
          y: 0.54
          width: 0.23
          height: 0.22
      visual_cue:
        kind: step_card
        color: green
        label: "Step 3: Set Bevel Segments = {{bevel_segments}}"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.05, y: 0.08, width: 0.68, height: 0.75 }
            min_delta_ratio: 0.015
          - kind: manual_confirm
        timeout_ms: 45000

    - id: trigger-render-image
      title: "Render Image / 触发渲染图像"
      instruction: "Open the top Render (渲染) menu and click Render Image (渲染图像), or press F12, then wait for the Blender Render window to settle."
      anchor_strategy:
        ax:
          role: "menu_item"
          name_contains: ["Render", "渲染"]
        vlm:
          visual_desc: "Render top-level menu item in Blender's top header bar"
          zoom_crop_hint: true
        relative_roi:
          x: 0.08
          y: 0.00
          width: 0.12
          height: 0.04
      visual_cue:
        kind: callout
        color: amber
        label: "Step 4: Click Render -> Render Image (F12)"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: window_title_change
            expected_contains: ["Blender Render", "Render Result"]
          - kind: roi_settled
            roi_relative: { x: 0.10, y: 0.10, width: 0.80, height: 0.80 }
            stable_ms: 1000
        timeout_ms: 90000
---

# Blender Bevel Modifier & Render Guide

## Steps
1. Select your mesh object and click the **Wrench (Modifiers)** icon in the Properties strip.
2. Choose **Add Modifier > Generate > Bevel**.
3. Set **Segments** to `{{bevel_segments}}` and verify smooth highlights in the 3D Viewport.
4. Click **Render > Render Image** (or press `F12`) to preview your camera render.
