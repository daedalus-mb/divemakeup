---
name: system-files-batch-rename
description: >-
  Guides the user step-by-step in macOS Finder or Windows File Explorer to safely
  select multiple files, optionally organize them into a subfolder, and batch-rename
  them without losing file extensions. Use when renaming a group of files cleanly.
license: Apache-2.0
compatibility: macOS Finder or Windows 10/11 File Explorer (read-only guide mode works without Accessibility write)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: productivity
  tags: "finder,explorer,files,batch-rename,organize,重命名,批量,文件夹"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
  apps:
    - display_name: Finder
      bundle_ids:
        - com.apple.finder
      title_patterns:
        - "Finder"
    - display_name: File Explorer
      executables:
        - explorer.exe
      title_patterns:
        - "File Explorer"
        - "文件资源管理器"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: select-target-files
      title: "Select Multiple Files / 选中目标文件"
      instruction: "Open the folder and select only the files you want to rename (Cmd+Click or Ctrl+Click individual files, or Shift+Click a range). Skip unrelated system files."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "tree_item"
          name_contains: ["Name", "Files", "名称"]
        vlm:
          visual_desc: "Main file listing area inside macOS Finder or Windows File Explorer"
          zoom_crop_hint: false
        relative_roi:
          x: 0.16
          y: 0.12
          width: 0.80
          height: 0.74
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Select the files to rename"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["selected", "items", "已选择", "个项目"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.16, y: 0.12, width: 0.80, height: 0.74 }
            min_delta_ratio: 0.02
          - kind: manual_confirm
        timeout_ms: 30000

    - id: organize-into-subfolder
      title: "Optional: Group into Subfolder / 可选：归入新子文件夹"
      instruction: "To keep the batch tidy, right-click the selection and choose New Folder with Selection (macOS), or create a New Folder (Windows) and move the files inside before renaming."
      anchor_strategy:
        ax:
          role: "menu_item"
          name_contains: ["New Folder", "新建文件夹"]
        vlm:
          visual_desc: "Context menu option for New Folder or New Folder with Selection in Finder or File Explorer"
          zoom_crop_hint: true
        relative_roi:
          x: 0.20
          y: 0.12
          width: 0.62
          height: 0.64
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Group into a clean subfolder (optional)"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.16, y: 0.12, width: 0.80, height: 0.74 }
            min_delta_ratio: 0.02
          - kind: roi_settled
            roi_relative: { x: 0.16, y: 0.12, width: 0.80, height: 0.74 }
            stable_ms: 600
          - kind: manual_confirm
        timeout_ms: 45000

    - id: open-batch-rename
      title: "Open Batch Rename / 打开批量重命名"
      instruction: "On macOS Finder, right-click the selected files and choose Rename... (重命名...). On Windows File Explorer, press F2 while the batch is selected to apply an indexed name pattern."
      anchor_strategy:
        ax:
          role: "menu_item"
          name_contains: ["Rename", "重命名"]
        vlm:
          visual_desc: "Rename menu item or inline filename input field for selected files"
          zoom_crop_hint: true
        relative_roi:
          x: 0.24
          y: 0.20
          width: 0.52
          height: 0.54
      visual_cue:
        kind: step_card
        color: amber
        label: "Step 3: Choose Rename... (Finder) or press F2 (Explorer)"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Rename Finder Items", "Format", "Replace Text", "格式", "重命名"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.24, y: 0.20, width: 0.52, height: 0.54 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 45000

    - id: confirm-new-filenames
      title: "Preview & Confirm Names / 预览并确认新文件名"
      instruction: "Preview the new naming pattern (keep original file extensions intact) and click Rename (重命名) or press Enter to apply. Use Undo (Cmd+Z / Ctrl+Z) immediately if needed."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Rename", "Apply", "OK", "重命名", "确定"]
        vlm:
          visual_desc: "Rename confirmation button and example preview inside the Finder Rename dialog or Explorer inline editor"
          zoom_crop_hint: true
        relative_roi:
          x: 0.24
          y: 0.26
          width: 0.54
          height: 0.46
      visual_cue:
        kind: callout
        color: green
        label: "Step 4: Verify preview and apply batch rename"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.16, y: 0.12, width: 0.80, height: 0.74 }
            min_delta_ratio: 0.02
          - kind: roi_settled
            roi_relative: { x: 0.16, y: 0.12, width: 0.80, height: 0.74 }
            stable_ms: 700
          - kind: manual_confirm
        timeout_ms: 45000
---

# System Files Batch Rename Guide (Finder & File Explorer)

## Safety Note
- Always keep file extensions unchanged (for example `.png`, `.pdf`, `.mp4`). Both macOS Finder (`Cmd+Z`) and Windows File Explorer (`Ctrl+Z`) let you undo an immediate batch rename.

## Steps
1. Select the exact files you want to rename.
2. Optionally group them into a new subfolder first so the batch stays isolated.
3. Open **Rename...** in macOS Finder or press **`F2`** on Windows File Explorer.
4. Preview the resulting filenames and apply the rename.
