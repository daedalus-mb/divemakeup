---
name: proxmox-ve-vm-snapshot
description: >-
  Guides the user step-by-step in the Proxmox VE Web UI to take a safe pre-change VM
  snapshot and verify TASK OK in the task log before making infrastructure changes. Use
  when the user asks how to snapshot a VM in Proxmox VE.
license: LicenseRef-MITNC-1.0
compatibility: Proxmox VE 8/9 Web UI in any modern desktop browser on macOS, Windows, or Linux (read-only ops guidance)
metadata:
  author: divemakeup-official
  version: "1.0.2"
  category: devops
  tags: "proxmox,pve,vm,snapshot,backup,virtual-machine"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: Proxmox VE Web UI
      title_patterns:
        - "Proxmox Virtual Environment"
        - "PVE"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  parameters:
    - name: snapshot_name
      type: string
      default: "pre-change-backup"
      required: false
      secret: false
      description: "Descriptive identifier for the VM snapshot."
  steps:
    - id: select-target-vm
      title: "Select Target VM"
      instruction: "In the left Server View resource tree, click the target VM you want to snapshot."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "tree_item"
          name_contains: ["qemu", "VM"]
        vlm:
          visual_desc: "Left Server View tree listing Proxmox nodes and QEMU virtual machines"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.12
          width: 0.20
          height: 0.72
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Select your target VM in Server View"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Snapshots", "Summary"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.20, y: 0.12, width: 0.78, height: 0.70 }
            min_delta_ratio: 0.03
        timeout_ms: 30000

    - id: open-snapshots-panel
      title: "Open Snapshots Tab"
      instruction: "In the middle VM navigation list, click Snapshots."
      anchor_strategy:
        ax:
          role: "tree_item"
          name_contains: ["Snapshots"]
        vlm:
          visual_desc: "Snapshots menu item in the middle VM submenu column of Proxmox VE"
          zoom_crop_hint: true
        relative_roi:
          x: 0.18
          y: 0.22
          width: 0.14
          height: 0.45
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Click Snapshots"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Take Snapshot"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.30, y: 0.14, width: 0.68, height: 0.65 }
            min_delta_ratio: 0.03
        timeout_ms: 30000

    - id: click-take-snapshot
      title: "Click Take Snapshot"
      instruction: "Click Take Snapshot in the toolbar, enter Name '{{snapshot_name}}', decide whether to include RAM, and click Take Snapshot to confirm."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Take Snapshot"]
        vlm:
          visual_desc: "Take Snapshot button at the top-left of the Proxmox Snapshots main pane"
          zoom_crop_hint: true
        relative_roi:
          x: 0.30
          y: 0.14
          width: 0.20
          height: 0.10
      visual_cue:
        kind: step_card
        color: amber
        label: "Step 3: Take Snapshot ({{snapshot_name}})"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Include RAM"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.30, y: 0.22, width: 0.42, height: 0.45 }
            min_delta_ratio: 0.04
          - kind: manual_confirm
        timeout_ms: 45000

    - id: confirm-snapshot-task
      title: "Verify TASK OK"
      instruction: "Wait for the bottom Tasks pane (or Task Viewer modal) to show TASK OK and confirm '{{snapshot_name}}' appears in the snapshot tree."
      anchor_strategy:
        ax:
          role: "text_field"
          name_contains: ["TASK OK", "Snapshot"]
        vlm:
          visual_desc: "Proxmox bottom Tasks status bar showing completed snapshot status TASK OK"
        relative_roi:
          x: 0.00
          y: 0.80
          width: 1.00
          height: 0.20
      visual_cue:
        kind: callout
        color: green
        label: "Step 4: Confirm TASK OK in bottom task log"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["TASK OK"]
          - kind: roi_settled
            roi_relative: { x: 0.30, y: 0.20, width: 0.68, height: 0.55 }
            stable_ms: 1000
          - kind: manual_confirm
        timeout_ms: 90000
---

# Proxmox VE VM Snapshot Guide

## Safety Note
- Operational infrastructure changes remain strictly **guide-only (`L0`)** so the operator verifies the exact VM ID and storage pool before snapping.

## Steps
1. Select the target VM in the left **Server View** tree.
2. Open **Snapshots** in the VM sidebar.
3. Click **Take Snapshot**, name it `{{snapshot_name}}`, and confirm.
4. Confirm **TASK OK** in the bottom Tasks log before modifying the VM.
