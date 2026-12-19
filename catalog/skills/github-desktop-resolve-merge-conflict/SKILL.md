---
name: github-desktop-resolve-merge-conflict
description: >-
  Guides the user step-by-step in GitHub Desktop to fetch origin, review conflicted
  files, open them in an external editor to resolve conflict markers, and verify clean
  commit readiness. Use when resolving Git merge conflicts with GitHub Desktop.
license: Apache-2.0
compatibility: GitHub Desktop 3.x on macOS, Windows, or Linux (read-only guide mode works without Accessibility write)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: developer
  tags: "git,github-desktop,merge,conflict,commit,合并冲突,提交"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
    - linux
  apps:
    - display_name: GitHub Desktop
      bundle_ids:
        - com.github.GitHubClient
      executables:
        - GitHubDesktop.exe
        - github-desktop
      wm_classes:
        - "GitHub Desktop"
        - github-desktop
      title_patterns:
        - "GitHub Desktop"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: fetch-origin-updates
      title: "Fetch Origin / 拉取远端更新"
      instruction: "Click Fetch origin (拉取远端) in the top toolbar so GitHub Desktop refreshes remote branch state and highlights any conflicts."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Fetch origin", "Pull origin", "Push origin", "拉取"]
        vlm:
          visual_desc: "Fetch origin button on the right side of the top repository toolbar in GitHub Desktop"
          zoom_crop_hint: true
        relative_roi:
          x: 0.48
          y: 0.02
          width: 0.30
          height: 0.10
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Click Fetch origin"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Pull origin", "Last fetched", "conflict", "Conflicts", "冲突"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.48, y: 0.02, width: 0.30, height: 0.10 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 30000

    - id: review-conflicted-files
      title: "Inspect Conflicted Files / 查看冲突文件列表"
      instruction: "Check the conflict dialog or the left Changes sidebar for files marked with yellow warning icons indicating merge conflicts."
      anchor_strategy:
        ax:
          role: "tree_item"
          name_contains: ["conflict", "Conflicts", "conflicted", "冲突"]
        vlm:
          visual_desc: "List of conflicted files with warning icons in GitHub Desktop's conflict modal or left Changes list"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.12
          width: 0.36
          height: 0.68
      visual_cue:
        kind: ghost_cursor
        color: amber
        label: "Step 2: Review every conflicted file"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.32, y: 0.14, width: 0.64, height: 0.68 }
            min_delta_ratio: 0.03
          - kind: roi_settled
            roi_relative: { x: 0.00, y: 0.12, width: 0.96, height: 0.72 }
            stable_ms: 600
          - kind: manual_confirm
        timeout_ms: 30000

    - id: open-in-external-editor
      title: "Open in Editor & Resolve / 在编辑器中解决冲突"
      instruction: "Click Open in your external editor next to a conflicted file. Keep the intended changes, remove all Git conflict marker lines (current, separator, and incoming), and save the file."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Open in", "Open", "编辑器"]
        vlm:
          visual_desc: "Open in editor button beside a conflicted file in GitHub Desktop"
          zoom_crop_hint: true
        relative_roi:
          x: 0.32
          y: 0.18
          width: 0.62
          height: 0.56
      visual_cue:
        kind: step_card
        color: purple
        label: "Step 3: Open in editor, remove markers, and save"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["No conflicts remaining", "Continue merge", "Resolved", "无冲突"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.25, y: 0.20, width: 0.55, height: 0.55 }
            min_delta_ratio: 0.02
          - kind: manual_confirm
        timeout_ms: 90000

    - id: verify-commit-readiness
      title: "Verify Clean Commit Readiness / 确认可提交状态"
      instruction: "Return to GitHub Desktop, confirm zero conflicted files remain, review the final diff, and verify the Continue merge (or Commit) button at the bottom-left is enabled before you commit."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["Continue merge", "Commit", "提交", "继续合并"]
        vlm:
          visual_desc: "Enabled Continue merge or Commit button at the bottom of the left sidebar in GitHub Desktop"
          zoom_crop_hint: true
        relative_roi:
          x: 0.00
          y: 0.72
          width: 0.36
          height: 0.26
      visual_cue:
        kind: callout
        color: green
        label: "Step 4: Confirm ready to continue merge / commit"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["Continue merge", "Commit", "Push origin", "提交"]
          - kind: roi_settled
            roi_relative: { x: 0.00, y: 0.70, width: 0.36, height: 0.28 }
            stable_ms: 700
          - kind: manual_confirm
        timeout_ms: 60000
---

# GitHub Desktop Resolve Merge Conflict Guide

## Safety Note
- This guide stays **read-only (`L0`)** so you inspect every diff carefully before finalizing a merge commit.

## Steps
1. Click **Fetch origin** in the top toolbar to refresh remote commits.
2. Review every file showing a conflict warning icon.
3. Click **Open in Editor**, reconcile the conflicting lines, remove all Git conflict markers, and save.
4. Return to GitHub Desktop, confirm zero conflicts remain, and verify **Continue merge** / **Commit** is enabled.
