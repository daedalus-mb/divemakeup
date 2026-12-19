---
name: obs-studio-mic-noise-suppression
description: >-
  Guides the user step-by-step in OBS Studio to add and configure a Noise Suppression
  audio filter (RNNoise or Speex) on the desktop microphone source in the Audio Mixer.
  Use when the user wants to reduce background fan, keyboard, or room noise on their mic.
license: Apache-2.0
compatibility: OBS Studio 29+ on macOS, Windows, or Linux (read-only guide mode works without Accessibility write)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: media
  tags: "obs,audio,microphone,noise-suppression,rnnoise,speex,麦克风,降噪"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: OBS Studio
      bundle_ids:
        - com.obsproject.obs-studio
      executables:
        - obs64.exe
        - obs
      wm_classes:
        - obs
        - com.obsproject.Studio
      title_patterns:
        - "OBS "
        - "OBS Studio"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  parameters:
    - name: suppression_method
      type: enum
      allowed_values: ["RNNoise", "Speex"]
      default: "RNNoise"
      required: false
      secret: false
      description: "Noise suppression algorithm (RNNoise for best quality, Speex for lower CPU usage)."
  steps:
    - id: open-mic-more-menu
      title: "Open Mic Audio Menu / 打开麦克风更多菜单"
      instruction: "In the Audio Mixer (混音器) dock at the bottom, click the three-dot menu icon next to your Mic/Aux (麦克风/辅助音频) track."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Mic/Aux", "More", "Properties", "麦克风", "更多"]
        vlm:
          visual_desc: "Three-dot menu button next to the Mic/Aux volume meter inside the OBS Studio Audio Mixer dock"
          zoom_crop_hint: true
        relative_roi:
          x: 0.28
          y: 0.66
          width: 0.26
          height: 0.22
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Open Mic/Aux menu in Audio Mixer"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Filters", "滤镜"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.28, y: 0.50, width: 0.26, height: 0.38 }
            min_delta_ratio: 0.04
          - kind: manual_confirm
        timeout_ms: 30000

    - id: select-filters-option
      title: "Select Filters / 选择滤镜"
      instruction: "Click Filters (滤镜) in the context menu to open the Audio Filters window for your microphone."
      anchor_strategy:
        ax:
          role: "menu_item"
          name_contains: ["Filters", "滤镜"]
        vlm:
          visual_desc: "Filters menu item in the Audio Mixer dropdown menu"
          zoom_crop_hint: true
        relative_roi:
          x: 0.28
          y: 0.50
          width: 0.24
          height: 0.35
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Click Filters"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: window_title_change
            expected_contains: ["Filters", "滤镜"]
          - kind: roi_settled
            roi_relative: { x: 0.15, y: 0.15, width: 0.70, height: 0.70 }
            stable_ms: 600
          - kind: manual_confirm
        timeout_ms: 30000

    - id: add-noise-suppression-filter
      title: "Add Noise Suppression Filter / 添加噪声抑制滤镜"
      instruction: "Click the plus (+) Add button at the bottom-left of the Filters dialog, select Noise Suppression (噪声抑制), and confirm the filter name."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Add", "Noise Suppression", "添加", "噪声抑制"]
        vlm:
          visual_desc: "Plus (+) Add button at the bottom-left of the Audio Filters panel in OBS Studio"
          zoom_crop_hint: true
        relative_roi:
          x: 0.12
          y: 0.70
          width: 0.22
          height: 0.16
      visual_cue:
        kind: step_card
        color: amber
        label: "Step 3: Click + and choose Noise Suppression"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["RNNoise", "Speex", "Method", "方法"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.36, y: 0.20, width: 0.50, height: 0.40 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 45000

    - id: select-suppression-method
      title: "Choose Method & Close / 选择降噪算法并关闭"
      instruction: "In the right-hand Method (方法) dropdown, select {{suppression_method}} (use RNNoise for higher quality or Speex for lower CPU usage), then click Close (关闭)."
      anchor_strategy:
        ax:
          role: "combo_box"
          name_contains: ["Method", "RNNoise", "Speex", "方法"]
        vlm:
          visual_desc: "Method dropdown selector on the right pane of the OBS Noise Suppression filter settings"
          zoom_crop_hint: true
        relative_roi:
          x: 0.38
          y: 0.22
          width: 0.48
          height: 0.28
      visual_cue:
        kind: callout
        color: green
        label: "Step 4: Select {{suppression_method}} and click Close"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.38, y: 0.22, width: 0.48, height: 0.28 }
            min_delta_ratio: 0.02
          - kind: roi_settled
            roi_relative: { x: 0.20, y: 0.20, width: 0.60, height: 0.55 }
            stable_ms: 700
          - kind: manual_confirm
        timeout_ms: 45000
---

# OBS Studio Microphone Noise Suppression Guide

## Prerequisites
- Confirm your active microphone track (usually **Mic/Aux**) is visible and unmuted in the **Audio Mixer** dock.
- Speak normally while checking the volume meter so you can judge noise reduction versus voice clarity.

## Steps
1. Click the three-dot menu icon next to **Mic/Aux** in the **Audio Mixer** dock.
2. Select **Filters** from the menu.
3. Click the **+** button at the bottom-left and choose **Noise Suppression**.
4. Pick **{{suppression_method}}** in the **Method** dropdown (`RNNoise` offers stronger voice isolation with more CPU; `Speex` is lightweight and adds a suppression level slider), then click **Close**.
