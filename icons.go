package main

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// The interface's icons are Bootstrap Icons (MIT), the set the web UI drew.
//
//go:embed icons/clipboard.svg
var clipboardSVG []byte

//go:embed icons/pin-angle.svg
var pinSVG []byte

//go:embed icons/display.svg
var displaySVG []byte

//go:embed icons/translate.svg
var translateSVG []byte

//go:embed icons/book.svg
var bookSVG []byte

//go:embed icons/journal-richtext.svg
var journalSVG []byte

//go:embed icons/bar-chart.svg
var chartSVG []byte

//go:embed icons/gear.svg
var gearSVG []byte

//go:embed icons/chevron-down.svg
var chevronDownSVG []byte

//go:embed icons/chevron-right.svg
var chevronRightSVG []byte

//go:embed icons/lightbulb.svg
var lightbulbSVG []byte

//go:embed icons/info-circle.svg
var infoCircleSVG []byte

//go:embed icons/check-lg.svg
var checkSVG []byte

//go:embed icons/play-fill.svg
var playSVG []byte

//go:embed icons/arrow-repeat.svg
var arrowRepeatSVG []byte

//go:embed icons/star.svg
var starSVG []byte

//go:embed icons/star-fill.svg
var starFillSVG []byte

//go:embed icons/volume-up-fill.svg
var volumeSVG []byte

//go:embed icons/x-lg.svg
var xSVG []byte

var (
	iconClipboard    = ui.MustParseSVG(clipboardSVG)
	iconPin          = ui.MustParseSVG(pinSVG)
	iconDisplay      = ui.MustParseSVG(displaySVG)
	iconTranslate    = ui.MustParseSVG(translateSVG)
	iconBook         = ui.MustParseSVG(bookSVG)
	iconJournal      = ui.MustParseSVG(journalSVG)
	iconChart        = ui.MustParseSVG(chartSVG)
	iconGear         = ui.MustParseSVG(gearSVG)
	iconChevronDown  = ui.MustParseSVG(chevronDownSVG)
	iconChevronRight = ui.MustParseSVG(chevronRightSVG)
	iconLightbulb    = ui.MustParseSVG(lightbulbSVG)
	iconInfoCircle   = ui.MustParseSVG(infoCircleSVG)
	iconCheck        = ui.MustParseSVG(checkSVG)
	iconPlay         = ui.MustParseSVG(playSVG)
	iconArrowRepeat  = ui.MustParseSVG(arrowRepeatSVG)
	iconStar         = ui.MustParseSVG(starSVG)
	iconStarFill     = ui.MustParseSVG(starFillSVG)
	iconVolume       = ui.MustParseSVG(volumeSVG)
	iconX            = ui.MustParseSVG(xSVG)
)
