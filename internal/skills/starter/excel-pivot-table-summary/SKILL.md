---
name: excel-pivot-table-summary
description: >-
  Guides the user step-by-step in Microsoft Excel to create a PivotTable summary from a
  tabular data range and configure Rows and Values fields. Use when the user asks how to
  build a PivotTable or summarize spreadsheet data in Excel.
license: Apache-2.0
compatibility: Microsoft Excel 365 / 2021+ on macOS or Windows (read-only guide mode)
metadata:
  author: divemakeup-official
  version: "1.0.0"
  category: productivity
  tags: "excel,pivottable,summary,spreadsheet,数据透视表,汇总"
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os:
    - darwin
    - windows
  apps:
    - display_name: Microsoft Excel
      bundle_ids:
        - com.microsoft.Excel
      executables:
        - excel.exe
      wm_classes:
        - excel
      title_patterns:
        - "Microsoft Excel"
        - "Excel"
  required_capabilities:
    - screen_read
    - ax_read
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: select-data-cell
      title: "Click Inside Data Table / 选中数据表内单元格"
      instruction: "Click any non-empty cell inside your header-labeled data range so Excel auto-detects the full table."
      precondition:
        active_app_match: true
        window_not_sensitive: true
      anchor_strategy:
        vlm:
          visual_desc: "Populated spreadsheet grid area with column headers in the active Excel worksheet"
        relative_roi:
          x: 0.05
          y: 0.22
          width: 0.65
          height: 0.55
      visual_cue:
        kind: spotlight
        color: cyan
        label: "Step 1: Select a cell inside your data table"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.05, y: 0.22, width: 0.65, height: 0.55 }
            min_delta_ratio: 0.01
          - kind: manual_confirm
        timeout_ms: 30000

    - id: open-insert-tab
      title: "Switch to Insert Tab / 切换到插入选项卡"
      instruction: "Click the Insert (插入) tab in the top ribbon bar."
      anchor_strategy:
        ax:
          role: "tab"
          name_contains: ["Insert", "插入"]
        vlm:
          visual_desc: "Insert tab in the top Microsoft Excel ribbon"
          zoom_crop_hint: true
        relative_roi:
          x: 0.08
          y: 0.04
          width: 0.14
          height: 0.06
      visual_cue:
        kind: ghost_cursor
        color: blue
        label: "Step 2: Open Insert ribbon tab"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: ax_label_change
            expected_contains: ["PivotTable", "数据透视表"]
          - kind: roi_pixel_delta
            roi_relative: { x: 0.01, y: 0.08, width: 0.40, height: 0.12 }
            min_delta_ratio: 0.03
        timeout_ms: 30000

    - id: click-pivottable
      title: "Create PivotTable / 插入数据透视表"
      instruction: "Click PivotTable (数据透视表) on the left side of the Insert ribbon, then confirm New Worksheet and click OK."
      anchor_strategy:
        ax:
          role: "button"
          name_contains: ["PivotTable", "数据透视表"]
        vlm:
          visual_desc: "PivotTable button at the far left of the Insert ribbon toolbar"
          zoom_crop_hint: true
        relative_roi:
          x: 0.01
          y: 0.08
          width: 0.12
          height: 0.12
      visual_cue:
        kind: callout
        color: green
        label: "Step 3: Click PivotTable and confirm OK"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: window_title_change
            expected_contains: ["Create PivotTable", "创建数据透视表"]
          - kind: roi_settled
            roi_relative: { x: 0.72, y: 0.18, width: 0.27, height: 0.72 }
            stable_ms: 600
        timeout_ms: 45000

    - id: configure-pivot-fields
      title: "Assign Rows & Values / 拖拽行与数值字段"
      instruction: "In the right-side PivotTable Fields pane, drag your category column to Rows (行) and your numeric metric column to Values (值)."
      anchor_strategy:
        ax:
          role: "tree_item"
          name_contains: ["PivotTable Fields", "数据透视表字段"]
        vlm:
          visual_desc: "PivotTable Fields sidebar on the right edge of Excel with Rows and Values drop zones"
          zoom_crop_hint: true
        relative_roi:
          x: 0.74
          y: 0.20
          width: 0.25
          height: 0.72
      visual_cue:
        kind: step_card
        color: amber
        label: "Step 4: Drag category to Rows and metric to Values"
      postcondition_verify:
        mode: any_of
        checks:
          - kind: roi_pixel_delta
            roi_relative: { x: 0.04, y: 0.22, width: 0.60, height: 0.60 }
            min_delta_ratio: 0.03
          - kind: manual_confirm
        timeout_ms: 60000
---

# Excel PivotTable Summary Guide

## Steps
1. Click inside your structured table with column headers in Row 1.
2. Open the **Insert** ribbon tab.
3. Click **PivotTable** and confirm **New Worksheet** to avoid overwriting source rows.
4. Drag grouping columns into **Rows** and numeric columns into **Values** on the right pane.
