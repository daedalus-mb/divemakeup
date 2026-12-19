---
name: docker-desktop-container-logs
description: >-
  Guides the user step-by-step in Docker Desktop to locate an exited or unhealthy
  container, inspect its recent stdout/stderr logs, and verify its port mappings.
  Use when troubleshooting a container that stopped or failed its health check.
license: Apache-2.0
compatibility: Docker Desktop 4.x on macOS, Windows, or Linux (read-only guide mode works without Accessibility write)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: devops
  tags: "docker,container,logs,ports,unhealthy,exited,容器,日志,端口"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: Docker Desktop
      bundle_ids:
        - com.electron.dockerdesktop
      executables:
        - "Docker Desktop.exe"
        - docker-desktop
      wm_classes:
        - docker-desktop
        - "Docker Desktop"
      title_patterns:
        - "Docker Desktop"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: open-containers-view
      title: "Open Containers View / 打开容器列表"
      instruction: "Click Containers (容器) in the left navigation sidebar of Docker Desktop to view all running, exited, and unhealthy containers."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Containers", "容器"]
        vlm:
          visual_desc: "Containers navigation item near the top of the left sidebar in Docker Desktop"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.08
          width: 0.19
          height: 0.18
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Open Containers list"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Status", "Port", "Exited", "Running", "容器"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.18, y: 0.12, width: 0.80, height: 0.72 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 30000

    - id: select-target-container
      title: "Select Exited/Unhealthy Container / 选择异常容器"
      instruction: "Find the container marked Exited (已退出) or Unhealthy (不健康) in the table, note its Port(s) column, and click the container name to open its detail view."
      anchor_strategy:
        ax:
          role: "link"
          name_contains: ["Exited", "Unhealthy", "Running"]
        vlm:
          visual_desc: "Container table rows showing status badges such as Exited or Unhealthy and clickable container names"
          zoom_crop_hint: false
        relative_roi:
          x: 0.19
          y: 0.18
          width: 0.78
          height: 0.64
      visual_cue:
        kind: ghost_cursor
        color: red
        label: "Step 2: Click the Exited or Unhealthy container"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Logs", "Inspect", "Exec", "Files", "日志"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.19, y: 0.10, width: 0.79, height: 0.76 }
            min_delta_ratio: 0.04
          - kind: manual_confirm
        timeout_ms: 30000

    - id: inspect-container-logs
      title: "Inspect Recent Logs / 查看近期日志"
      instruction: "Click the Logs (日志) tab and scroll to the newest lines at the bottom to spot startup errors, missing environment variables, or port conflicts."
      anchor_strategy:
        ax:
          role: "tab"
          name_contains: ["Logs", "日志"]
        vlm:
          visual_desc: "Logs tab inside the container detail page showing stdout and stderr output"
          zoom_crop_hint: true
        relative_roi:
          x: 0.19
          y: 0.14
          width: 0.78
          height: 0.72
      visual_cue:
        kind: step_card
        color: amber
        label: "Step 3: Review stdout/stderr error lines in Logs"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_settled
            roi_relative: { x: 0.19, y: 0.22, width: 0.78, height: 0.64 }
            stable_ms: 700
          - kind: roi_pixel_delta
            roi_relative: { x: 0.19, y: 0.22, width: 0.78, height: 0.64 }
            min_delta_ratio: 0.02
          - kind: manual_confirm
        timeout_ms: 45000

    - id: verify-port-mappings
      title: "Verify Port Mappings / 核对端口映射"
      instruction: "Switch to the Inspect (检查) tab to verify Host-to-Container port mappings, volume mounts, and exit code. Do not share secret values shown in environment variables."
      anchor_strategy:
        ax:
          role: "tab"
          name_contains: ["Inspect", "Ports", "检查", "端口"]
        vlm:
          visual_desc: "Inspect tab showing container port bindings, mounts, and status metadata"
          zoom_crop_hint: true
        relative_roi:
          x: 0.19
          y: 0.14
          width: 0.78
          height: 0.72
      visual_cue:
        kind: callout
        color: green
        label: "Step 4: Confirm port mappings in Inspect"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Ports", "Mounts", "Network", "端口"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.19, y: 0.20, width: 0.78, height: 0.66 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 45000
---

# Docker Desktop Container Logs & Port Check Guide

## Safety Note
- Avoid pasting raw container environment variables or log lines that might contain API keys, tokens, or passwords.

## Steps
1. Open **Containers** in the left navigation bar.
2. Click the **Exited** or **Unhealthy** container to enter its detail view.
3. Review the **Logs** tab from the bottom upward to identify the root cause.
4. Open the **Inspect** tab to confirm host-to-container **Port** bindings and exit status.
