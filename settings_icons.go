package main

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// The settings page's icons: thin outlines in the selection bar's style,
// drawn for the app.
//
//go:embed icons/line-sparkle.svg
var lineSparkleSVG []byte

//go:embed icons/line-card.svg
var lineCardSVG []byte

//go:embed icons/line-keyboard.svg
var lineKeyboardSVG []byte

//go:embed icons/line-cursor.svg
var lineCursorSVG []byte

//go:embed icons/line-terminal.svg
var lineTerminalSVG []byte

//go:embed icons/line-shield.svg
var lineShieldSVG []byte

//go:embed icons/line-globe.svg
var lineGlobeSVG []byte

//go:embed icons/line-info.svg
var lineInfoSVG []byte

//go:embed icons/line-plus.svg
var linePlusSVG []byte

//go:embed icons/line-arrow-up.svg
var lineArrowUpSVG []byte

//go:embed icons/line-capture.svg
var lineCaptureSVG []byte

//go:embed icons/line-x.svg
var lineXSVG []byte

//go:embed icons/line-eye.svg
var lineEyeSVG []byte

//go:embed icons/line-eye-off.svg
var lineEyeOffSVG []byte

//go:embed icons/line-reset.svg
var lineResetSVG []byte

var (
	lineIconSparkle  = ui.MustParseSVG(lineSparkleSVG)
	lineIconCard     = ui.MustParseSVG(lineCardSVG)
	lineIconKeyboard = ui.MustParseSVG(lineKeyboardSVG)
	lineIconCursor   = ui.MustParseSVG(lineCursorSVG)
	lineIconTerminal = ui.MustParseSVG(lineTerminalSVG)
	lineIconShield   = ui.MustParseSVG(lineShieldSVG)
	lineIconGlobe    = ui.MustParseSVG(lineGlobeSVG)
	lineIconInfo     = ui.MustParseSVG(lineInfoSVG)
	lineIconPlus     = ui.MustParseSVG(linePlusSVG)
	lineIconArrowUp  = ui.MustParseSVG(lineArrowUpSVG)
	lineIconCapture  = ui.MustParseSVG(lineCaptureSVG)
	lineIconX        = ui.MustParseSVG(lineXSVG)
	lineIconEye      = ui.MustParseSVG(lineEyeSVG)
	lineIconEyeOff   = ui.MustParseSVG(lineEyeOffSVG)
	lineIconReset    = ui.MustParseSVG(lineResetSVG)
)
