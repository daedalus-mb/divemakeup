package ui

import "strings"

// officialSkillDisplayCopy holds localized 8-language UI display copy for an official
// Desktop Skill. Execution metadata and SKILL.md files remain strictly English-canonical.
type officialSkillDisplayCopy struct {
	Title       locale8
	Description locale8
}

// officialSkillsCatalogI18n maps all 6 embedded starter skills and all 7 community catalog
// skills by their canonical slug to natural 8-language titles and descriptions.
var officialSkillsCatalogI18n = map[string]officialSkillDisplayCopy{
	// --- 6 Starter Built-in Skills (internal/skills/starter/*/SKILL.md) ---
	"blender-bevel-modifier-render": {
		Title: locale8{
			zh: "Blender 倒角修改器与预览渲染",
			tw: "Blender 倒角修改器與預覽算圖",
			en: "Blender Bevel Modifier & Render",
			ja: "Blender ベベルモディファイアーとプレビュー描画",
			de: "Blender: Bevel-Modifier & Vorschau-Render",
			ko: "Blender 베벨 모디파이어 및 미리보기 렌더링",
			es: "Blender: modificador Bevel y renderizado",
			fr: "Blender : modificateur Bevel et rendu",
		},
		Description: locale8{
			zh: "分步引导在 Blender 中为选中网格添加倒角修改器、调整分段以获得平滑高光边缘，并触发预览相机渲染。",
			tw: "分步引導在 Blender 中為選取網格新增倒角修改器、調整分段以獲得平滑高光邊緣，並觸發預覽相機算圖。",
			en: "Guides you step-by-step in Blender to add a Bevel modifier to the selected mesh, tune segments for smooth specular edges, and run a preview camera render.",
			ja: "Blender で選択メッシュにベベルモディファイアーを追加し、セグメント数を調整して滑らかなハイライトを作り、プレビューレンダリングを実行します。",
			de: "Führt Schritt für Schritt in Blender durch das Hinzufügen eines Bevel-Modifiers, das Einstellen der Segmente für weiche Kanten und das Starten eines Vorschau-Renders.",
			ko: "Blender에서 선택한 메시에 베벨 모디파이어를 추가하고 세그먼트를 조정해 부드러운 하이라이트를 만든 뒤 미리보기 카메라 렌더링을 실행하도록 안내합니다.",
			es: "Te guía paso a paso en Blender para añadir un modificador Bevel a la malla seleccionada, ajustar los segmentos para bordes suaves y lanzar un render de vista previa.",
			fr: "Vous guide étape par étape dans Blender pour ajouter un modificateur Bevel au maillage sélectionné, régler les segments pour des arêtes lisses et lancer un rendu de prévisualisation.",
		},
	},
	"excel-pivot-table-summary": {
		Title: locale8{
			zh: "Excel 数据透视表汇总",
			tw: "Excel 樞紐分析表彙總",
			en: "Excel PivotTable Summary",
			ja: "Excel ピボットテーブル集計",
			de: "Excel: PivotTable-Zusammenfassung",
			ko: "Excel 피벗 테이블 요약",
			es: "Excel: resumen con tabla dinámica",
			fr: "Excel : résumé par tableau croisé dynamique",
		},
		Description: locale8{
			zh: "分步引导在 Microsoft Excel 中基于表格数据区域创建数据透视表，并配置行与值字段完成快速汇总。",
			tw: "分步引導在 Microsoft Excel 中依據表格資料範圍建立樞紐分析表，並設定列與值欄位完成快速彙總。",
			en: "Guides you step-by-step in Microsoft Excel to create a PivotTable summary from a tabular data range and configure Rows and Values fields.",
			ja: "Microsoft Excel で表データ範囲からピボットテーブルを作成し、行と値のフィールドを設定して集計する手順を案内します。",
			de: "Führt Schritt für Schritt in Microsoft Excel durch das Erstellen einer PivotTable aus einem Tabellenbereich und das Einrichten von Zeilen- und Wertefeldern.",
			ko: "Microsoft Excel에서 표 데이터 범위로 피벗 테이블을 만들고 행 및 값 필드를 구성해 요약하도록 단계별로 안내합니다.",
			es: "Te guía paso a paso en Microsoft Excel para crear una tabla dinámica a partir de un rango tabular y configurar los campos de Filas y Valores.",
			fr: "Vous guide étape par étape dans Microsoft Excel pour créer un tableau croisé dynamique à partir d'une plage de données et configurer les champs Lignes et Valeurs.",
		},
	},
	"photoshop-export-transparent-png": {
		Title: locale8{
			zh: "Photoshop 导出透明 PNG",
			tw: "Photoshop 匯出透明 PNG",
			en: "Photoshop Export Transparent PNG",
			ja: "Photoshop 透過 PNG 書き出し",
			de: "Photoshop: Transparentes PNG exportieren",
			ko: "Photoshop 투명 PNG 내보내기",
			es: "Photoshop: exportar PNG transparente",
			fr: "Photoshop : exporter un PNG transparent",
		},
		Description: locale8{
			zh: "分步引导通过“导出为”将当前 Adobe Photoshop 文档导出为透明 PNG，并在保存前核对格式、透明通道与缩放倍率。",
			tw: "分步引導透過「轉存為」將目前 Adobe Photoshop 文件匯出為透明 PNG，並在儲存前核對格式、透明色版與縮放倍率。",
			en: "Guides you step-by-step in Adobe Photoshop to export the active document as a transparent PNG via Export As, checking format, transparency, and scale before saving.",
			ja: "Adobe Photoshop の「書き出し形式」を使って、フォーマット・透明チャンネル・倍率を確認しながら透過 PNG として保存する手順を案内します。",
			de: "Führt Schritt für Schritt in Adobe Photoshop durch den Export als transparentes PNG über Exportieren als und prüft Format, Transparenz und Skalierung.",
			ko: "Adobe Photoshop에서 내보내기 형식을 통해 형식, 투명도 및 배율 설정을 확인한 뒤 투명 PNG로 저장하도록 안내합니다.",
			es: "Te guía paso a paso en Adobe Photoshop para exportar el documento activo como PNG transparente mediante Exportar como, revisando formato, transparencia y escala.",
			fr: "Vous guide étape par étape dans Adobe Photoshop pour exporter le document actif en PNG transparent via Exporter sous, en vérifiant le format, la transparence et l'échelle.",
		},
	},
	"proxmox-ve-vm-snapshot": {
		Title: locale8{
			zh: "Proxmox VE 虚拟机快照",
			tw: "Proxmox VE 虛擬機快照",
			en: "Proxmox VE VM Snapshot",
			ja: "Proxmox VE 仮想マシンスナップショット",
			de: "Proxmox VE: VM-Snapshot erstellen",
			ko: "Proxmox VE 가상 머신 스냅샷",
			es: "Proxmox VE: instantánea de máquina virtual",
			fr: "Proxmox VE : instantané de machine virtuelle",
		},
		Description: locale8{
			zh: "分步引导在 Proxmox VE 网页界面中创建安全的变更前虚拟机快照，并在任务日志中确认 TASK OK 后再执行后续操作。",
			tw: "分步引導在 Proxmox VE 網頁介面中建立安全的變更前虛擬機快照，並在任務紀錄中確認 TASK OK 後再執行後續操作。",
			en: "Guides you step-by-step in the Proxmox VE Web UI to take a safe pre-change VM snapshot and confirm TASK OK in the task log before making changes.",
			ja: "Proxmox VE Web UI で変更前の安全な VM スナップショットを取得し、タスクログで TASK OK を確認する手順を案内します。",
			de: "Führt Schritt für Schritt in der Proxmox VE-Weboberfläche durch das Erstellen eines sicheren VM-Snapshots vor Änderungen und die Prüfung von TASK OK im Protokoll.",
			ko: "Proxmox VE 웹 UI에서 변경 전 안전한 VM 스냅샷을 생성하고 작업 로그에서 TASK OK를 확인하도록 단계별로 안내합니다.",
			es: "Te guía paso a paso en la interfaz web de Proxmox VE para crear una instantánea segura de la VM antes de cambios y verificar TASK OK en el registro.",
			fr: "Vous guide étape par étape dans l'interface web Proxmox VE pour créer un instantané de VM avant modification et vérifier TASK OK dans le journal.",
		},
	},
	"vscode-go-delve-debug": {
		Title: locale8{
			zh: "VS Code 调试 Go（Delve）",
			tw: "VS Code 除錯 Go（Delve）",
			en: "VS Code Go Delve Debug",
			ja: "VS Code Go Delve デバッグ",
			de: "VS Code: Go-Debugging mit Delve",
			ko: "VS Code Go Delve 디버깅",
			es: "VS Code: depuración Go con Delve",
			fr: "VS Code : débogage Go avec Delve",
		},
		Description: locale8{
			zh: "分步引导在 Visual Studio Code 中为 Go 文件设置断点、打开运行和调试面板、启动 Delve 调试会话并查看调用堆栈。",
			tw: "分步引導在 Visual Studio Code 中為 Go 檔案設定中斷點、開啟執行與除錯面板、啟動 Delve 除錯工作階段並檢視呼叫堆疊。",
			en: "Guides you step-by-step in Visual Studio Code to set a breakpoint in a Go file, open Run and Debug, launch a Delve session, and inspect the Call Stack.",
			ja: "Visual Studio Code で Go ファイルにブレークポイントを設定し、実行とデバッグから Delve セッションを開始してコールスタックを確認します。",
			de: "Führt Schritt für Schritt in Visual Studio Code durch das Setzen eines Haltepunkts in Go, das Starten einer Delve-Debug-Sitzung und das Prüfen des Aufrufstapels.",
			ko: "Visual Studio Code에서 Go 파일에 중단점을 설정하고 실행 및 디버그에서 Delve 세션을 시작한 뒤 호출 스택을 확인하도록 안내합니다.",
			es: "Te guía paso a paso en Visual Studio Code para fijar un punto de interrupción en Go, iniciar una sesión de Delve y revisar la pila de llamadas.",
			fr: "Vous guide étape par étape dans Visual Studio Code pour placer un point d'arrêt Go, lancer une session Delve et inspecter la pile d'appels.",
		},
	},
	"wordpress-permalink-ssl-check": {
		Title: locale8{
			zh: "WordPress 固定链接与 SSL 检查",
			tw: "WordPress 永久連結與 SSL 檢查",
			en: "WordPress Permalink & SSL Check",
			ja: "WordPress パーマリンクと SSL 点検",
			de: "WordPress: Permalinks & SSL prüfen",
			ko: "WordPress 고유주소 및 SSL 점검",
			es: "WordPress: enlaces permanentes y SSL",
			fr: "WordPress : permaliens et état SSL",
		},
		Description: locale8{
			zh: "分步引导在 WordPress 后台刷新并验证对 SEO 友好的固定链接，并在不改动服务器凭据的前提下检查站点健康 HTTPS/SSL 状态。",
			tw: "分步引導在 WordPress 後台重新整理並驗證對 SEO 友善的永久連結，並在不修改伺服器憑證的情況下檢查網站健康 HTTPS/SSL 狀態。",
			en: "Guides you step-by-step in WordPress Admin to flush and verify SEO-friendly permalinks and inspect Site Health HTTPS/SSL status without modifying server credentials.",
			ja: "WordPress 管理画面で SEO に適したパーマリンクを更新・確認し、サーバー認証情報を変更せずにサイトヘルスの HTTPS/SSL 状態を点検します。",
			de: "Führt Schritt für Schritt im WordPress-Admin durch das Aktualisieren von Permalinks und die Prüfung des HTTPS/SSL-Status im Website-Zustand.",
			ko: "WordPress 관리자 화면에서 고유주소를 갱신하고 서버 자격 증명 변경 없이 사이트 건강 HTTPS/SSL 상태를 확인하도록 안내합니다.",
			es: "Te guía paso a paso en WordPress Admin para actualizar y comprobar los enlaces permanentes y revisar el estado HTTPS/SSL en Salud del sitio.",
			fr: "Vous guide étape par étape dans l'administration WordPress pour actualiser les permaliens et vérifier l'état HTTPS/SSL dans Santé du site.",
		},
	},

	// --- 7 Community Catalog Skills (catalog/skills/*/SKILL.md) ---
	"cloudflare-dashboard-dns-ssl-check": {
		Title: locale8{
			zh: "Cloudflare DNS 与 SSL 检查",
			tw: "Cloudflare DNS 與 SSL 檢查",
			en: "Cloudflare DNS & SSL Check",
			ja: "Cloudflare DNS と SSL 点検",
			de: "Cloudflare: DNS- & SSL-Prüfung",
			ko: "Cloudflare DNS 및 SSL 점검",
			es: "Cloudflare: revisión de DNS y SSL",
			fr: "Cloudflare : vérification DNS et SSL",
		},
		Description: locale8{
			zh: "分步引导在浏览器 Cloudflare 控制台检查 A/CNAME 记录代理状态，并确认 SSL/TLS 加密模式已设置为完全（严格）。",
			tw: "分步引導在瀏覽器 Cloudflare 主控台檢查 A/CNAME 記錄代理狀態，並確認 SSL/TLS 加密模式已設為完全（嚴格）。",
			en: "Guides you step-by-step in the Cloudflare Dashboard to verify that A/CNAME DNS records are proxied properly and SSL/TLS encryption is set to Full (Strict).",
			ja: "ブラウザの Cloudflare ダッシュボードで A/CNAME レコードのプロキシ状態と、SSL/TLS 暗号化モードがフル（厳密）になっているか確認します。",
			de: "Führt Schritt für Schritt im Cloudflare-Dashboard durch die Prüfung proxierter A/CNAME-Einträge und des SSL/TLS-Modus Vollständig (Strikt).",
			ko: "브라우저의 Cloudflare 대시보드에서 A/CNAME 레코드의 프록시 상태와 SSL/TLS 암호화 모드가 전체(엄격)인지 확인하도록 안내합니다.",
			es: "Te guía paso a paso en el panel de Cloudflare para comprobar que los registros A/CNAME estén con proxy y el modo SSL/TLS en Completo (Estricto).",
			fr: "Vous guide étape par étape dans le tableau de bord Cloudflare pour vérifier les enregistrements A/CNAME proxifiés et le mode SSL/TLS Complet (Strict).",
		},
	},
	"davinci-resolve-subtitle-export": {
		Title: locale8{
			zh: "DaVinci Resolve 字幕视频导出",
			tw: "DaVinci Resolve 字幕影片匯出",
			en: "DaVinci Resolve Subtitle Export",
			ja: "DaVinci Resolve 字幕付き動画書き出し",
			de: "DaVinci Resolve: Video mit Untertiteln exportieren",
			ko: "DaVinci Resolve 자막 영상 내보내기",
			es: "DaVinci Resolve: exportar vídeo con subtítulos",
			fr: "DaVinci Resolve : exporter avec sous-titres",
		},
		Description: locale8{
			zh: "分步引导在 DaVinci Resolve 切换至交付页面、选择 H.264 Master MP4 预设、核对音频与字幕轨导出选项并加入渲染队列。",
			tw: "分步引導在 DaVinci Resolve 切換至交付頁面、選擇 H.264 Master MP4 預設集、核對音訊與字幕軌匯出選項並加入算圖佇列。",
			en: "Guides you step-by-step in DaVinci Resolve to open the Deliver page, pick the H.264 Master MP4 preset, confirm audio and subtitle settings, and add the job to the Render Queue.",
			ja: "DaVinci Resolve のデリバーページで H.264 Master MP4 プリセットを選び、音声・字幕トラック設定を確認してレンダーキューに追加します。",
			de: "Führt Schritt für Schritt in DaVinci Resolve durch die Deliver-Seite, das H.264-Master-MP4-Preset, die Audio-/Untertitel-Einstellungen und die Render-Warteschlange.",
			ko: "DaVinci Resolve 딜리버 페이지에서 H.264 Master MP4 프리셋을 선택하고 오디오 및 자막 트랙 설정을 확인한 뒤 렌더 대기열에 추가하도록 안내합니다.",
			es: "Te guía paso a paso en DaVinci Resolve para abrir la página Entrega, elegir el ajuste H.264 Master MP4, revisar audio y subtítulos y añadir el trabajo a la cola.",
			fr: "Vous guide étape par étape dans DaVinci Resolve pour ouvrir l'onglet Exportation, choisir H.264 Master MP4, vérifier l'audio et les sous-titres et ajouter le rendu à la file.",
		},
	},
	"docker-desktop-container-logs": {
		Title: locale8{
			zh: "Docker Desktop 容器日志排查",
			tw: "Docker Desktop 容器紀錄排查",
			en: "Docker Desktop Container Logs",
			ja: "Docker Desktop コンテナログ調査",
			de: "Docker Desktop: Container-Logs prüfen",
			ko: "Docker Desktop 컨테이너 로그 확인",
			es: "Docker Desktop: registros de contenedores",
			fr: "Docker Desktop : journaux de conteneurs",
		},
		Description: locale8{
			zh: "分步引导在 Docker Desktop 定位已退出或不健康的容器，查看最近的标准输出/错误日志并核对其端口映射。",
			tw: "分步引導在 Docker Desktop 定位已退出或不健康的容器，檢視最近的標準輸出/錯誤紀錄並核對其連接埠對應。",
			en: "Guides you step-by-step in Docker Desktop to locate an exited or unhealthy container, inspect its recent stdout/stderr logs, and verify its port mappings.",
			ja: "Docker Desktop で停止または異常状態のコンテナを見つけ、直近の stdout/stderr ログとポートマッピングを確認する手順を案内します。",
			de: "Führt Schritt für Schritt in Docker Desktop zum Auffinden beendeter oder fehlerhafter Container, zum Prüfen der Logs und der Port-Weiterleitungen.",
			ko: "Docker Desktop에서 종료되었거나 비정상 상태인 컨테이너를 찾아 최근 stdout/stderr 로그와 포트 매핑을 확인하도록 안내합니다.",
			es: "Te guía paso a paso en Docker Desktop para localizar un contenedor detenido o en mal estado, revisar sus registros recientes y comprobar los puertos.",
			fr: "Vous guide étape par étape dans Docker Desktop pour repérer un conteneur arrêté ou défaillant, consulter ses journaux récents et vérifier ses redirections de ports.",
		},
	},
	"figma-auto-layout-export": {
		Title: locale8{
			zh: "Figma 自动布局与切图导出",
			tw: "Figma 自動佈局與素材匯出",
			en: "Figma Auto Layout & Export",
			ja: "Figma オートレイアウトと書き出し",
			de: "Figma: Auto-Layout & Export",
			ko: "Figma 오토 레이아웃 및 내보내기",
			es: "Figma: Auto Layout y exportación",
			fr: "Figma : Auto Layout et exportation",
		},
		Description: locale8{
			zh: "分步引导在 Figma 桌面端或浏览器中为选中画框应用自动布局，并配置清晰的多倍图 PNG 或 SVG 导出参数。",
			tw: "分步引導在 Figma 桌面版或瀏覽器中為選取畫框套用自動佈局，並設定清晰的縮放 PNG 或 SVG 匯出參數。",
			en: "Guides you step-by-step in Figma (Desktop or Browser) to apply Auto Layout to a selected frame and configure crisp scaled PNG or SVG export settings.",
			ja: "Figma（デスクトップまたはブラウザ）で選択フレームにオートレイアウトを適用し、鮮明な PNG または SVG 書き出し設定を構成します。",
			de: "Führt Schritt für Schritt in Figma durch das Anwenden von Auto-Layout auf einen Rahmen und das Einrichten scharfer PNG- oder SVG-Exportoptionen.",
			ko: "Figma(데스크톱 또는 브라우저)에서 선택한 프레임에 오토 레이아웃을 적용하고 선명한 배율 PNG 또는 SVG 내보내기를 설정하도록 안내합니다.",
			es: "Te guía paso a paso en Figma para aplicar Auto Layout al marco seleccionado y configurar una exportación limpia en PNG o SVG.",
			fr: "Vous guide étape par étape dans Figma pour appliquer Auto Layout au cadre sélectionné et configurer un export net en PNG ou SVG.",
		},
	},
	"github-desktop-resolve-merge-conflict": {
		Title: locale8{
			zh: "GitHub Desktop 合并冲突解决",
			tw: "GitHub Desktop 合併衝突解決",
			en: "GitHub Desktop Merge Conflict Resolution",
			ja: "GitHub Desktop マージ競合の解決",
			de: "GitHub Desktop: Merge-Konflikte lösen",
			ko: "GitHub Desktop 병합 충돌 해결",
			es: "GitHub Desktop: resolver conflictos de fusión",
			fr: "GitHub Desktop : résoudre un conflit de fusion",
		},
		Description: locale8{
			zh: "分步引导在 GitHub Desktop 拉取远端更新、定位冲突文件、用外部编辑器清理冲突标记，并确认提交前状态整洁。",
			tw: "分步引導在 GitHub Desktop 拉取遠端更新、定位衝突檔案、用外部編輯器清理衝突標記，並確認提交前狀態整潔。",
			en: "Guides you step-by-step in GitHub Desktop to fetch origin, review conflicted files, resolve conflict markers in an external editor, and verify clean commit readiness.",
			ja: "GitHub Desktop で origin を取得し、競合ファイルを外部エディタで解消してコミット準備が整った状態を確認する手順を案内します。",
			de: "Führt Schritt für Schritt in GitHub Desktop durch das Abrufen von Origin, das Prüfen und Lösen von Konfliktmarkierungen im Editor und die Commit-Kontrolle.",
			ko: "GitHub Desktop에서 origin을 가져오고 충돌 파일을 외부 편집기로 열어 충돌 표시를 정리한 뒤 커밋 가능 상태를 확인하도록 안내합니다.",
			es: "Te guía paso a paso en GitHub Desktop para obtener cambios de origin, resolver los marcadores de conflicto en tu editor y verificar un commit limpio.",
			fr: "Vous guide étape par étape dans GitHub Desktop pour récupérer origin, corriger les marqueurs de conflit dans un éditeur externe et vérifier l'état avant validation.",
		},
	},
	"obs-studio-mic-noise-suppression": {
		Title: locale8{
			zh: "OBS Studio 麦克风降噪滤镜",
			tw: "OBS Studio 麥克風降噪濾鏡",
			en: "OBS Studio Mic Noise Suppression",
			ja: "OBS Studio マイクノイズ抑制",
			de: "OBS Studio: Mikrofon-Rauschunterdrückung",
			ko: "OBS Studio 마이크 노이즈 억제",
			es: "OBS Studio: supresión de ruido del micrófono",
			fr: "OBS Studio : suppression du bruit micro",
		},
		Description: locale8{
			zh: "分步引导在 OBS Studio 混音器中为麦克风音源添加并配置噪声抑制滤镜（RNNoise 或 Speex），有效减弱风扇、键盘与环境底噪。",
			tw: "分步引導在 OBS Studio 混音器中為麥克風音源新增並設定雜訊抑制濾鏡（RNNoise 或 Speex），有效減弱風扇、鍵盤與環境底噪。",
			en: "Guides you step-by-step in OBS Studio to add and configure a Noise Suppression audio filter (RNNoise or Speex) on your mic source in the Audio Mixer.",
			ja: "OBS Studio の音声ミキサーでマイク入力にノイズ抑制フィルター（RNNoise または Speex）を追加し、ファンやキーボード音を軽減します。",
			de: "Führt Schritt für Schritt in OBS Studio durch das Hinzufügen eines Rauschunterdrückungs-Filters (RNNoise oder Speex) im Audiomixer.",
			ko: "OBS Studio 오디오 믹서에서 마이크 소스에 노이즈 억제 필터(RNNoise 또는 Speex)를 추가해 팬 및 키보드 소음을 줄이도록 안내합니다.",
			es: "Te guía paso a paso en OBS Studio para añadir y ajustar un filtro de supresión de ruido (RNNoise o Speex) al micrófono en el mezclador.",
			fr: "Vous guide étape par étape dans OBS Studio pour ajouter et régler un filtre de suppression de bruit (RNNoise ou Speex) sur le microphone dans le mélangeur.",
		},
	},
	"system-files-batch-rename": {
		Title: locale8{
			zh: "系统文件安全批量重命名",
			tw: "系統檔案安全批次重新命名",
			en: "System Files Batch Rename",
			ja: "システムファイル一括リネーム",
			de: "Systemdateien sicher umbenennen",
			ko: "시스템 파일 일괄 이름 변경",
			es: "Renombrar archivos por lotes",
			fr: "Renommage par lot de fichiers",
		},
		Description: locale8{
			zh: "分步引导在 macOS 访达或 Windows 文件资源管理器中安全多选文件、按需整理到子文件夹，并在保留扩展名的前提下批量重命名。",
			tw: "分步引導在 macOS Finder 或 Windows 檔案總管中安全多選檔案、視需要整理到子資料夾，並在保留副檔名的前提下批次重新命名。",
			en: "Guides you step-by-step in macOS Finder or Windows File Explorer to select multiple files safely, optionally organize them into a subfolder, and batch-rename without losing extensions.",
			ja: "macOS Finder や Windows エクスプローラーで複数ファイルを安全に選択し、拡張子を保持したまま一括リネームする手順を案内します。",
			de: "Führt Schritt für Schritt im macOS Finder oder Windows Explorer durch das sichere Auswählen und Umbenennen mehrerer Dateien ohne Verlust der Dateiendungen.",
			ko: "macOS Finder 또는 Windows 파일 탐색기에서 여러 파일을 안전하게 선택하고 확장자를 유지한 채 일괄 이름을 변경하도록 안내합니다.",
			es: "Te guía paso a paso en Finder (macOS) o Explorador de archivos (Windows) para seleccionar varios archivos y renombrarlos por lotes conservando las extensiones.",
			fr: "Vous guide étape par étape dans le Finder (macOS) ou l'Explorateur (Windows) pour sélectionner plusieurs fichiers et les renommer par lot sans perdre leurs extensions.",
		},
	},
}

// isOfficialRemoteSkillAuthor reports whether author matches Dive Makeup's verified
// official catalog publisher identity so community entries sharing an official slug
// can never spoof official localized copy.
func isOfficialRemoteSkillAuthor(author string) bool {
	return strings.EqualFold(strings.TrimSpace(author), "divemakeup-official")
}

// localizedSkillDisplay resolves an official skill's localized display title and description
// for lang. Third-party or user-recorded skills fall back safely to fallbackTitle/fallbackDesc.
func localizedSkillDisplay(lang Language, slug, fallbackTitle, fallbackDesc string) (title, desc string, localized bool) {
	entry, ok := officialSkillsCatalogI18n[strings.TrimSpace(slug)]
	if !ok {
		return fallbackTitle, fallbackDesc, false
	}
	return entry.Title.pick(lang), entry.Description.pick(lang), true
}

// skillMatchesSearch matches query case-insensitively against the skill slug, raw description,
// app summary (and optional author metadata), AND both the localized and canonical English
// catalog title/description when slug is an official skill.
func skillMatchesSearch(lang Language, slug, rawDesc, appsSummary, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	parts := make([]string, 0, 7)
	parts = append(parts, slug, rawDesc, appsSummary)
	if entry, ok := officialSkillsCatalogI18n[strings.TrimSpace(slug)]; ok {
		parts = append(parts,
			entry.Title.pick(lang),
			entry.Description.pick(lang),
			entry.Title.en,
			entry.Description.en,
		)
	}
	hay := strings.ToLower(strings.Join(parts, " "))
	return strings.Contains(hay, q)
}
