---
name: vscode-go-delve-debug
description: >-
  Guides the user step-by-step in Visual Studio Code to set a breakpoint in a Go file,
  open Run and Debug, launch a Delve debug session, and inspect the Call Stack. Use when
  the user asks how to debug Go code with Delve in VS Code.
license: Apache-2.0
compatibility: Visual Studio Code with Go extension (Delve) on macOS, Windows, or Linux
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: developer
  tags: "vscode,go,golang,delve,debug,breakpoint,调试,断点"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: Visual Studio Code
      bundle_ids:
        - com.microsoft.VSCode
      executables:
        - code.exe
        - code
      wm_classes:
        - code
        - Code
      title_patterns:
        - "Visual Studio Code"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: set-breakpoint-gutter
      title: "Set Breakpoint in Gutter / 在行号左侧打断点"
      instruction: "Click the left margin (gutter) next to a Go statement in your editor to place a red breakpoint dot."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        vlm:
          visual_desc: "Line-number gutter on the left edge of the active Go editor tab in VS Code"
          zoom_crop_hint: true
        relative_roi:
          x: 0.16
          y: 0.12
          width: 0.08
          height: 0.65
      visual_cue:
        kind: spotlight
        color: red
        label: "Step 1: Click line gutter to add red breakpoint"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.16, y: 0.12, width: 0.08, height: 0.65 }
            min_delta_ratio: 0.01
          - kind: manual_confirm
        timeout_ms: 30000

    - id: open-run-debug-view
      title: "Open Run and Debug / 打开运行和调试侧栏"
      instruction: "Click the Run and Debug (play-bug) icon in the left Activity Bar."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Run and Debug", "运行和调试"]
        vlm:
          visual_desc: "Play triangle with bug icon in the far-left VS Code Activity Bar"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.18
          width: 0.05
          height: 0.20
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Open Run and Debug sidebar"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Start Debugging", "Run and Debug", "开始调试"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.04, y: 0.08, width: 0.22, height: 0.78 }
            min_delta_ratio: 0.04
        timeout_ms: 30000

    - id: start-delve-debugging
      title: "Start Delve Session / 启动 Delve 调试"
      instruction: "Click the green Start Debugging triangle (or press F5) to launch Go via Delve and watch the bottom status bar turn orange."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Start Debugging", "Run and Debug", "开始调试"]
        vlm:
          visual_desc: "Green Play button at the top of the VS Code Run and Debug panel"
          zoom_crop_hint: true
        relative_roi:
          x: 0.04
          y: 0.08
          width: 0.20
          height: 0.14
      visual_cue:
        kind: callout
        color: green
        label: "Step 3: Click Start Debugging (F5)"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Call Stack", "Variables", "调用堆栈"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.00, y: 0.94, width: 1.00, height: 0.06 }
            min_delta_ratio: 0.10
        timeout_ms: 45000

    - id: inspect-call-stack
      title: "Inspect Variables & Call Stack / 检查变量与调用栈"
      instruction: "Use the top floating Debug toolbar (Step Over / Step Into / Continue) while inspecting live goroutines and Variables on the left."
      anchor_strategy:
        ax:
          role: "tree_item"
          name_contains: ["Call Stack", "Variables", "调用堆栈"]
        vlm:
          visual_desc: "Variables and Call Stack panels in the left Run and Debug sidebar"
        relative_roi:
          x: 0.04
          y: 0.15
          width: 0.22
          height: 0.72
      visual_cue:
        kind: step_card
        color: cyan
        label: "Step 4: Inspect Variables & Call Stack"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_settled
            roi_relative: { x: 0.04, y: 0.15, width: 0.22, height: 0.72 }
            stable_ms: 800
          - kind: manual_confirm
        timeout_ms: 60000
---

# VS Code Go Delve Debugging Guide

## Steps
1. Click the editor gutter to set a red breakpoint in your `.go` file.
2. Open the **Run and Debug** Activity Bar view.
3. Launch **Start Debugging (`F5`)** to attach Delve.
4. Inspect **Variables** and **Call Stack** and step through execution safely.
