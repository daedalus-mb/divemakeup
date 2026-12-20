package domain

import (
	"errors"
	"fmt"
	"math"
)

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// Point is a 2D floating-point coordinate.
type Point struct {
	X float64
	Y float64
}

// Valid reports whether both coordinates are finite.
func (p Point) Valid() bool {
	return finite(p.X) && finite(p.Y)
}

// Size is a 2D floating-point extent.
type Size struct {
	Width  float64
	Height float64
}

// Valid reports whether width and height are finite and strictly positive.
func (s Size) Valid() bool {
	return finite(s.Width) && finite(s.Height) && s.Width > 0 && s.Height > 0
}

// Rect is a floating-point rectangle defined by origin (X, Y) and extent (Width, Height).
// Continuous containment uses half-open intervals [X, X+Width) x [Y, Y+Height) to prevent
// ambiguous ownership along shared tile borders.
type Rect struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

// Contains reports whether finite point p lies inside the half-open box [X, X+Width) x [Y, Y+Height).
func (r Rect) Contains(p Point) bool {
	if !r.Valid() || !p.Valid() {
		return false
	}
	return p.X >= r.X && p.X < r.X+r.Width && p.Y >= r.Y && p.Y < r.Y+r.Height
}

// Valid reports whether all fields and derived right/bottom edges are finite with positive extent.
func (r Rect) Valid() bool {
	return finite(r.X) && finite(r.Y) &&
		finite(r.Width) && finite(r.Height) &&
		r.Width > 0 && r.Height > 0 &&
		finite(r.X+r.Width) && finite(r.Y+r.Height)
}

func rectsOverlap(a, b Rect) bool {
	return a.X < b.X+b.Width &&
		b.X < a.X+a.Width &&
		a.Y < b.Y+b.Height &&
		b.Y < a.Y+a.Height
}

func rectContainsRect(outer, inner Rect) bool {
	return inner.X >= outer.X &&
		inner.Y >= outer.Y &&
		inner.X+inner.Width <= outer.X+outer.Width &&
		inner.Y+inner.Height <= outer.Y+outer.Height
}

// Insets represents non-negative padding around a frame.
type Insets struct {
	Top    float64
	Right  float64
	Bottom float64
	Left   float64
}

// Valid reports whether all insets are finite and non-negative.
func (in Insets) Valid() bool {
	return finite(in.Top) && finite(in.Right) && finite(in.Bottom) && finite(in.Left) &&
		in.Top >= 0 && in.Right >= 0 && in.Bottom >= 0 && in.Left >= 0
}

// Matrix3x3 is a 2D affine transformation matrix stored in row-major order.
type Matrix3x3 [9]float64

// IdentityMatrix returns the 3x3 identity matrix.
func IdentityMatrix() Matrix3x3 {
	return Matrix3x3{
		1, 0, 0,
		0, 1, 0,
		0, 0, 1,
	}
}

// TranslateMatrix returns a 2D translation matrix.
func TranslateMatrix(tx, ty float64) Matrix3x3 {
	return Matrix3x3{
		1, 0, tx,
		0, 1, ty,
		0, 0, 1,
	}
}

// ScaleMatrix returns a 2D scaling matrix.
func ScaleMatrix(sx, sy float64) Matrix3x3 {
	return Matrix3x3{
		sx, 0, 0,
		0, sy, 0,
		0, 0, 1,
	}
}

// Mul multiplies two 3x3 matrices (a * b).
func (a Matrix3x3) Mul(b Matrix3x3) Matrix3x3 {
	var out Matrix3x3
	for row := 0; row < 3; row++ {
		for col := 0; col < 3; col++ {
			out[row*3+col] = a[row*3+0]*b[0*3+col] + a[row*3+1]*b[1*3+col] + a[row*3+2]*b[2*3+col]
		}
	}
	return out
}

// Apply transforms a 2D point by the affine matrix.
func (a Matrix3x3) Apply(p Point) Point {
	return Point{
		X: a[0]*p.X + a[1]*p.Y + a[2],
		Y: a[3]*p.X + a[4]*p.Y + a[5],
	}
}

// Invert returns the inverse of an affine Matrix3x3 (bottom row [0, 0, 1]).
func (a Matrix3x3) Invert() (Matrix3x3, error) {
	for _, v := range a {
		if !finite(v) {
			return Matrix3x3{}, errors.New("geometry: non-finite matrix element")
		}
	}
	det := a[0]*a[4] - a[1]*a[3]
	if !finite(det) || math.Abs(det) < 1e-12 {
		return Matrix3x3{}, errors.New("geometry: singular affine matrix")
	}
	invDet := 1.0 / det
	b0 := a[4] * invDet
	b1 := -a[1] * invDet
	b3 := -a[3] * invDet
	b4 := a[0] * invDet
	b2 := -(b0*a[2] + b1*a[5])
	b5 := -(b3*a[2] + b4*a[5])
	inv := Matrix3x3{
		b0, b1, b2,
		b3, b4, b5,
		0, 0, 1,
	}
	for _, v := range inv {
		if !finite(v) {
			return Matrix3x3{}, errors.New("geometry: inverse matrix overflow")
		}
	}
	return inv, nil
}

// DisplayTransform describes how one authorized display tile inside a composed
// model image maps through:
//
//	Model composed space -> Unrotated panel pixel space (CropRect) ->
//	Rotated OS display-local physical space -> Virtual desktop physical & logical space ->
//	Local ScreenOverlay DIP/Point space.
//
// Continuous coordinates follow [0, W) x [0, H) half-open bounds.
type DisplayTransform struct {
	DisplayID       string
	Authorized      bool
	IsPrimaryActive bool

	// TileRect is the rectangle occupied by this display inside the composed image sent to the model.
	TileRect Rect
	// Padding is non-negative letterbox/border inset inside TileRect holding no display content.
	Padding Insets
	// UnrotatedPanelSize is the native physical panel size before OS display rotation.
	// If zero, it is derived from PhysicalBounds by swapping width/height for 90/270 rotations.
	UnrotatedPanelSize Size
	// CropRect is the captured region in the display's unrotated local physical panel space.
	CropRect Rect
	// PhysicalBounds is the OS-reported (already rotated) physical pixel rectangle in virtual desktop space.
	PhysicalBounds Rect
	// LogicalBounds is the OS-reported (already rotated) logical DIP/Point rectangle in virtual desktop space.
	LogicalBounds Rect
	// ScaleFactor is physical pixels per logical unit (e.g., 1.0, 1.25, 1.5, 2.0).
	ScaleFactor float64
	// RotationDegrees is clockwise OS display rotation: 0, 90, 180, or 270.
	RotationDegrees int
	// OverlayOrigin is the local origin of the display's ScreenOverlay window in desktop logical coordinates.
	OverlayOrigin Point
}

// EffectivePanelSize returns the unrotated physical panel dimensions.
func (d DisplayTransform) EffectivePanelSize() Size {
	if d.UnrotatedPanelSize.Width != 0 || d.UnrotatedPanelSize.Height != 0 {
		return d.UnrotatedPanelSize
	}
	if d.RotationDegrees == 90 || d.RotationDegrees == 270 {
		return Size{Width: d.PhysicalBounds.Height, Height: d.PhysicalBounds.Width}
	}
	return Size{Width: d.PhysicalBounds.Width, Height: d.PhysicalBounds.Height}
}

// ContentTileRect returns TileRect minus Padding.
func (d DisplayTransform) ContentTileRect() Rect {
	return Rect{
		X:      d.TileRect.X + d.Padding.Left,
		Y:      d.TileRect.Y + d.Padding.Top,
		Width:  d.TileRect.Width - d.Padding.Left - d.Padding.Right,
		Height: d.TileRect.Height - d.Padding.Top - d.Padding.Bottom,
	}
}

// Validate checks geometric and numerical finiteness invariants for this display tile.
func (d DisplayTransform) Validate() error {
	if d.DisplayID == "" {
		return errors.New("geometry: display ID is required")
	}
	if !d.TileRect.Valid() {
		return fmt.Errorf("geometry: invalid tile rect for display %s", d.DisplayID)
	}
	if !d.Padding.Valid() {
		return fmt.Errorf("geometry: invalid negative or non-finite padding for display %s", d.DisplayID)
	}
	if !d.ContentTileRect().Valid() {
		return fmt.Errorf("geometry: invalid content tile rect for display %s", d.DisplayID)
	}
	if !d.PhysicalBounds.Valid() || !d.LogicalBounds.Valid() {
		return fmt.Errorf("geometry: invalid display bounds for display %s", d.DisplayID)
	}
	if !d.OverlayOrigin.Valid() {
		return fmt.Errorf("geometry: invalid overlay origin for display %s", d.DisplayID)
	}
	if !finite(d.ScaleFactor) || d.ScaleFactor <= 0 {
		return fmt.Errorf("geometry: invalid scale factor %.4f for display %s", d.ScaleFactor, d.DisplayID)
	}
	switch d.RotationDegrees {
	case 0, 90, 180, 270:
	default:
		return fmt.Errorf("geometry: unsupported rotation %d for display %s", d.RotationDegrees, d.DisplayID)
	}

	panel := d.EffectivePanelSize()
	if !panel.Valid() {
		return fmt.Errorf("geometry: invalid unrotated panel size for display %s", d.DisplayID)
	}
	// Verify rotated PhysicalBounds matches unrotated panel dimensions.
	expectedDispW, expectedDispH := panel.Width, panel.Height
	if d.RotationDegrees == 90 || d.RotationDegrees == 270 {
		expectedDispW, expectedDispH = panel.Height, panel.Width
	}
	if math.Abs(d.PhysicalBounds.Width-expectedDispW) > 1e-3 || math.Abs(d.PhysicalBounds.Height-expectedDispH) > 1e-3 {
		return fmt.Errorf("geometry: physical bounds (%.2fx%.2f) incompatible with panel size (%.2fx%.2f) at rotation %d for display %s",
			d.PhysicalBounds.Width, d.PhysicalBounds.Height, panel.Width, panel.Height, d.RotationDegrees, d.DisplayID)
	}

	if !d.CropRect.Valid() {
		return fmt.Errorf("geometry: invalid crop rect for display %s", d.DisplayID)
	}
	panelRect := Rect{X: 0, Y: 0, Width: panel.Width, Height: panel.Height}
	if !rectContainsRect(panelRect, d.CropRect) {
		return fmt.Errorf("geometry: crop rect exceeds unrotated panel bounds for display %s", d.DisplayID)
	}
	return nil
}

// panelToDisplay transforms continuous coordinates from unrotated panel space [0,W)x[0,H)
// into OS rotated display-local physical space.
func panelToDisplay(p Point, panelW, panelH float64, rotation int) Point {
	switch rotation {
	case 90:
		return Point{X: panelH - p.Y, Y: p.X}
	case 180:
		return Point{X: panelW - p.X, Y: panelH - p.Y}
	case 270:
		return Point{X: p.Y, Y: panelW - p.X}
	default:
		return p
	}
}

// displayToPanel is the exact continuous inverse of panelToDisplay.
func displayToPanel(p Point, panelW, panelH float64, rotation int) Point {
	switch rotation {
	case 90:
		return Point{X: p.Y, Y: panelH - p.X}
	case 180:
		return Point{X: panelW - p.X, Y: panelH - p.Y}
	case 270:
		return Point{X: panelW - p.Y, Y: p.X}
	default:
		return p
	}
}

// ModelToPanelPhysical maps a point inside ContentTileRect (composed model image space)
// into unrotated panel physical coordinates within CropRect.
func (d DisplayTransform) ModelToPanelPhysical(p Point) (Point, error) {
	if err := d.Validate(); err != nil {
		return Point{}, err
	}
	content := d.ContentTileRect()
	if !content.Contains(p) {
		return Point{}, fmt.Errorf("geometry: point (%.2f, %.2f) outside tile for display %s", p.X, p.Y, d.DisplayID)
	}

	u := (p.X - content.X) / content.Width
	v := (p.Y - content.Y) / content.Height

	var ur, vr float64
	switch d.RotationDegrees {
	case 0:
		ur, vr = u, v
	case 90:
		ur, vr = v, 1.0-u
	case 180:
		ur, vr = 1.0-u, 1.0-v
	case 270:
		ur, vr = 1.0-v, u
	}

	out := Point{
		X: d.CropRect.X + ur*d.CropRect.Width,
		Y: d.CropRect.Y + vr*d.CropRect.Height,
	}
	if !out.Valid() {
		return Point{}, errors.New("geometry: non-finite panel physical point")
	}
	return out, nil
}

// PanelPhysicalToModel maps an unrotated panel physical point back into composed model image space.
func (d DisplayTransform) PanelPhysicalToModel(panelPt Point) (Point, error) {
	if err := d.Validate(); err != nil {
		return Point{}, err
	}
	if !panelPt.Valid() {
		return Point{}, errors.New("geometry: non-finite panel point")
	}
	ur := (panelPt.X - d.CropRect.X) / d.CropRect.Width
	vr := (panelPt.Y - d.CropRect.Y) / d.CropRect.Height
	if !finite(ur) || !finite(vr) || ur < 0 || ur > 1 || vr < 0 || vr > 1 {
		return Point{}, fmt.Errorf("geometry: panel point (%.2f, %.2f) outside crop rect for display %s", panelPt.X, panelPt.Y, d.DisplayID)
	}

	var u, v float64
	switch d.RotationDegrees {
	case 0:
		u, v = ur, vr
	case 90:
		u, v = 1.0-vr, ur
	case 180:
		u, v = 1.0-ur, 1.0-vr
	case 270:
		u, v = vr, 1.0-ur
	}

	content := d.ContentTileRect()
	out := Point{
		X: content.X + u*content.Width,
		Y: content.Y + v*content.Height,
	}
	if !out.Valid() {
		return Point{}, errors.New("geometry: non-finite model point")
	}
	return out, nil
}

// MappedPoint holds all coordinate representations derived from a model-space point.
type MappedPoint struct {
	TopologyRevision     uint64
	DisplayID            string
	TileRect             Rect
	ModelPoint           Point
	PanelPhysical        Point // unrotated native panel physical coordinates
	DisplayLocalPhysical Point // OS-rotated display-local physical coordinates
	DesktopPhysical      Point // virtual desktop physical coordinates
	DesktopLogical       Point // virtual desktop logical DIP/Points (supports negative coordinates)
	OverlayLocal         Point // display overlay window local DIP/Points
}

// CompositionLayout describes the full multi-tile layout of a frame sent to a model.
type CompositionLayout struct {
	TopologyRevision uint64
	EncodedSize      Size
	Tiles            []DisplayTransform
}

// Validate ensures all tiles are valid, authorized, inside EncodedSize, and non-overlapping.
func (c CompositionLayout) Validate() error {
	if !c.EncodedSize.Valid() {
		return errors.New("geometry: encoded size must be finite and positive")
	}
	if len(c.Tiles) == 0 {
		return errors.New("geometry: composition layout requires at least one tile")
	}
	encodedRect := Rect{X: 0, Y: 0, Width: c.EncodedSize.Width, Height: c.EncodedSize.Height}
	seen := make(map[string]struct{}, len(c.Tiles))
	for i, t := range c.Tiles {
		if !t.Authorized {
			return fmt.Errorf("geometry: unauthorized display %s must not enter composition layout", t.DisplayID)
		}
		if err := t.Validate(); err != nil {
			return err
		}
		if !rectContainsRect(encodedRect, t.TileRect) {
			return fmt.Errorf("geometry: tile rect for display %s exceeds encoded image bounds", t.DisplayID)
		}
		if _, dup := seen[t.DisplayID]; dup {
			return fmt.Errorf("geometry: duplicate display %s in composition layout", t.DisplayID)
		}
		seen[t.DisplayID] = struct{}{}

		contentI := t.ContentTileRect()
		for j := 0; j < i; j++ {
			if rectsOverlap(contentI, c.Tiles[j].ContentTileRect()) {
				return fmt.Errorf("geometry: overlapping display tiles %s and %s", t.DisplayID, c.Tiles[j].DisplayID)
			}
		}
	}
	return nil
}

// MapModelPoint maps a floating-point coordinate in composed model image space
// through ModelToCompositionTile -> PanelPhysical -> RotatedDisplayPhysical ->
// DesktopPhysical -> DesktopLogical -> DesktopToOverlay.
func (c CompositionLayout) MapModelPoint(p Point) (MappedPoint, error) {
	if !p.Valid() {
		return MappedPoint{}, errors.New("geometry: non-finite model point")
	}
	if err := c.Validate(); err != nil {
		return MappedPoint{}, err
	}
	for _, t := range c.Tiles {
		content := t.ContentTileRect()
		if !content.Contains(p) {
			continue
		}
		panelPhys, err := t.ModelToPanelPhysical(p)
		if err != nil {
			return MappedPoint{}, err
		}
		panel := t.EffectivePanelSize()
		dispLocalPhys := panelToDisplay(panelPhys, panel.Width, panel.Height, t.RotationDegrees)

		desktopPhys := Point{
			X: t.PhysicalBounds.X + dispLocalPhys.X,
			Y: t.PhysicalBounds.Y + dispLocalPhys.Y,
		}
		// LogicalBounds and PhysicalBounds share the same rotated orientation.
		scaleX := t.LogicalBounds.Width / t.PhysicalBounds.Width
		scaleY := t.LogicalBounds.Height / t.PhysicalBounds.Height
		desktopLogical := Point{
			X: t.LogicalBounds.X + dispLocalPhys.X*scaleX,
			Y: t.LogicalBounds.Y + dispLocalPhys.Y*scaleY,
		}
		overlayLocal := Point{
			X: desktopLogical.X - t.OverlayOrigin.X,
			Y: desktopLogical.Y - t.OverlayOrigin.Y,
		}
		if !desktopPhys.Valid() || !desktopLogical.Valid() || !overlayLocal.Valid() {
			return MappedPoint{}, errors.New("geometry: mapped coordinates overflowed to non-finite value")
		}
		return MappedPoint{
			TopologyRevision:     c.TopologyRevision,
			DisplayID:            t.DisplayID,
			TileRect:             t.TileRect,
			ModelPoint:           p,
			PanelPhysical:        panelPhys,
			DisplayLocalPhysical: dispLocalPhys,
			DesktopPhysical:      desktopPhys,
			DesktopLogical:       desktopLogical,
			OverlayLocal:         overlayLocal,
		}, nil
	}
	return MappedPoint{}, fmt.Errorf("geometry: model point (%.2f, %.2f) does not fall in any authorized tile", p.X, p.Y)
}

// DesktopUsesPhysicalCoords reports whether OS desktop/window/pointer coordinates use
// physical virtual-desktop pixels (Windows) rather than logical points/DIPs (macOS/Linux).
func DesktopUsesPhysicalCoords(goos string) bool {
	return goos == "windows"
}

// ContainsDesktopPoint reports whether pt lies within this tile's authoritative desktop
// coordinate bounds (PhysicalBounds when physicalSpace is true, LogicalBounds otherwise).
// Only when the preferred rectangle is unset/invalid does it fall back to the other valid rect
// so minimal unit-test fixtures continue working without weakening real layouts.
func (t DisplayTransform) ContainsDesktopPoint(pt Point, physicalSpace bool) bool {
	if !pt.Valid() {
		return false
	}
	if physicalSpace {
		if t.PhysicalBounds.Valid() {
			return t.PhysicalBounds.Contains(pt)
		}
		return t.LogicalBounds.Valid() && t.LogicalBounds.Contains(pt)
	}
	if t.LogicalBounds.Valid() {
		return t.LogicalBounds.Contains(pt)
	}
	return t.PhysicalBounds.Valid() && t.PhysicalBounds.Contains(pt)
}

// MapDesktopLogicalToModel maps a virtual desktop logical point on displayID back
// into composed model image space for round-trip verification and cursor projection.
func (c CompositionLayout) MapDesktopLogicalToModel(displayID string, logical Point) (Point, error) {
	if !logical.Valid() {
		return Point{}, errors.New("geometry: non-finite logical point")
	}
	if err := c.Validate(); err != nil {
		return Point{}, err
	}
	for _, t := range c.Tiles {
		if t.DisplayID != displayID {
			continue
		}
		scaleX := t.PhysicalBounds.Width / t.LogicalBounds.Width
		scaleY := t.PhysicalBounds.Height / t.LogicalBounds.Height
		dispLocalPhys := Point{
			X: (logical.X - t.LogicalBounds.X) * scaleX,
			Y: (logical.Y - t.LogicalBounds.Y) * scaleY,
		}
		panel := t.EffectivePanelSize()
		panelPhys := displayToPanel(dispLocalPhys, panel.Width, panel.Height, t.RotationDegrees)
		return t.PanelPhysicalToModel(panelPhys)
	}
	return Point{}, fmt.Errorf("geometry: display %s not present in composition layout", displayID)
}

// MapDesktopPhysicalToModel maps a virtual desktop physical pixel point on displayID back
// into composed model image space (used on Windows where pointer/window coordinates are physical).
func (c CompositionLayout) MapDesktopPhysicalToModel(displayID string, physical Point) (Point, error) {
	if !physical.Valid() {
		return Point{}, errors.New("geometry: non-finite physical point")
	}
	if err := c.Validate(); err != nil {
		return Point{}, err
	}
	for _, t := range c.Tiles {
		if t.DisplayID != displayID {
			continue
		}
		dispLocalPhys := Point{
			X: physical.X - t.PhysicalBounds.X,
			Y: physical.Y - t.PhysicalBounds.Y,
		}
		panel := t.EffectivePanelSize()
		panelPhys := displayToPanel(dispLocalPhys, panel.Width, panel.Height, t.RotationDegrees)
		return t.PanelPhysicalToModel(panelPhys)
	}
	return Point{}, fmt.Errorf("geometry: display %s not present in composition layout", displayID)
}

// MapDesktopPointToModel maps a virtual desktop point on displayID into composed model image space
// according to the caller's explicit coordinate space (physical pixels vs logical points/DIPs).
func (c CompositionLayout) MapDesktopPointToModel(displayID string, pt Point, physicalSpace bool) (Point, error) {
	if physicalSpace {
		return c.MapDesktopPhysicalToModel(displayID, pt)
	}
	return c.MapDesktopLogicalToModel(displayID, pt)
}

// ProjectPhysicalToOverlayLocal converts a display-local rotated physical pixel coordinate
// directly into the target display's Overlay window local DIP space using ONLY per-display
// local scale and MyGo's actual overlayInset (overlayContentOrigin - mygoDisplayOrigin).
// This avoids mixing cross-display global virtual DIP origins (which diverge by hundreds of
// DIPs on Windows mixed-DPI monitors) and removes macOS WorkArea menu-bar offsets cleanly.
func ProjectPhysicalToOverlayLocal(dispLocalPhys Point, displayPhysSize Size, mygoDisplayLogicalSize Size, overlayInset Point) (Point, error) {
	if !dispLocalPhys.Valid() || !displayPhysSize.Valid() || !mygoDisplayLogicalSize.Valid() || !overlayInset.Valid() {
		return Point{}, errors.New("geometry: invalid display-local projection inputs")
	}
	localDIP := Point{
		X: dispLocalPhys.X * mygoDisplayLogicalSize.Width / displayPhysSize.Width,
		Y: dispLocalPhys.Y * mygoDisplayLogicalSize.Height / displayPhysSize.Height,
	}
	out := Point{
		X: localDIP.X - overlayInset.X,
		Y: localDIP.Y - overlayInset.Y,
	}
	if !out.Valid() {
		return Point{}, errors.New("geometry: projected overlay local point overflowed")
	}
	return out, nil
}

// MapModelPointToOverlay maps a composed model-space point and projects its DisplayLocalPhysical
// coordinate onto the target display's actual MyGo Overlay surface in one step.
func (c CompositionLayout) MapModelPointToOverlay(p Point, mygoDisplayLogicalSize Size, overlayInset Point) (MappedPoint, error) {
	mp, err := c.MapModelPoint(p)
	if err != nil {
		return MappedPoint{}, err
	}
	var physSize Size
	for _, t := range c.Tiles {
		if t.DisplayID == mp.DisplayID {
			physSize = Size{Width: t.PhysicalBounds.Width, Height: t.PhysicalBounds.Height}
			break
		}
	}
	ovLocal, err := ProjectPhysicalToOverlayLocal(mp.DisplayLocalPhysical, physSize, mygoDisplayLogicalSize, overlayInset)
	if err != nil {
		return MappedPoint{}, err
	}
	mp.OverlayLocal = ovLocal
	return mp, nil
}
