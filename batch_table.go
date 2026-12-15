package main

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"time"

	imagedraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	remainingShelfLifeLabel = "До конца срока"
	expiredShelfLifeText    = "Срок истёк"
	expiryThisMonthText     = "В этом месяце"
	expiryUnderMonthText    = "Менее месяца"
)

//go:embed assets/cat-*.png
var batchCatAssets embed.FS

func batchCatPath(remaining string) string {
	switch remaining {
	case "":
		return "assets/cat-unknown.png"
	case expiredShelfLifeText:
		return "assets/cat-expired.png"
	default:
		if isNearExpiry(remaining) {
			return "assets/cat-near-expiry.png"
		}
		return "assets/cat-valid.png"
	}
}

func isNearExpiry(remaining string) bool {
	switch remaining {
	case expiryThisMonthText, expiryUnderMonthText, "1 мес", "2 мес":
		return true
	default:
		return false
	}
}

type tableRow struct {
	label string
	value string
}

func batchResultRows(brand Brand, batchCode string, result BatchResult, today time.Time) []tableRow {
	rows := []tableRow{{"Бренд", brand.Name}, {"Батч-код", batchCode}}
	if result.ProductionDate != "" {
		rows = append(rows, tableRow{"Произведено", result.ProductionDate})
	}
	if result.ShelfLifeMonths > 0 {
		rows = append(rows, tableRow{"Хранение закрытым", fmt.Sprintf("%d мес", result.ShelfLifeMonths)})
	}
	if result.ExpiryDate != "" {
		rows = append(rows, tableRow{"Годен до (оценка)", result.ExpiryDate})
	}
	if result.PAOMonths > 0 {
		rows = append(rows, tableRow{"После вскрытия", fmt.Sprintf("%d мес", result.PAOMonths)})
	}
	if remaining := remainingShelfLife(result, today); remaining != "" {
		rows = append(rows, tableRow{remainingShelfLifeLabel, remaining})
	}
	return rows
}

func remainingShelfLife(result BatchResult, today time.Time) string {
	if result.Status == "EXPIRED" || (result.RemainingMonths != nil && *result.RemainingMonths < 0) {
		return expiredShelfLifeText
	}

	expiry, err := time.Parse(time.DateOnly, result.ExpiryDateISO)
	if err == nil {
		layout := time.DateOnly
		if result.DatePrecision == "month" {
			layout = "2006-01"
		}
		expiryPeriod, currentPeriod := expiry.Format(layout), today.Format(layout)
		if expiryPeriod < currentPeriod {
			return expiredShelfLifeText
		}
		if result.DatePrecision == "month" && expiryPeriod == currentPeriod {
			return expiryThisMonthText
		}
	}
	if result.RemainingMonths == nil {
		return ""
	}
	if *result.RemainingMonths == 0 {
		return expiryUnderMonthText
	}
	return fmt.Sprintf("%d мес", *result.RemainingMonths)
}

func renderBatchTable(rows []tableRow, remaining string) (*bytes.Buffer, error) {
	const padding, rowHeight, titleHeight, fontSize = 28, 62, 72, 28
	const catSize, footerHeight = 100, 124
	regular, err := tableFont(goregular.TTF, fontSize)
	if err != nil {
		return nil, err
	}
	defer regular.Close()
	bold, err := tableFont(gobold.TTF, fontSize)
	if err != nil {
		return nil, err
	}
	defer bold.Close()

	const valueColumnWidth, lineHeight = 320, 36
	labelWidth := font.MeasureString(bold, "Показатель").Ceil()
	valueWidth := font.MeasureString(bold, "Значение").Ceil()
	valueLines := make([][]string, len(rows))
	footerTop := titleHeight + rowHeight
	for i, row := range rows {
		labelWidth = max(labelWidth, font.MeasureString(bold, row.label).Ceil())
		lines := wrapTableValue(row.value, bold, valueColumnWidth)
		valueLines[i] = lines
		footerTop += rowHeight + (len(lines)-1)*lineHeight
		for _, line := range lines {
			valueWidth = max(valueWidth, font.MeasureString(bold, line).Ceil())
		}
	}

	valueX := labelWidth + 3*padding
	height := footerTop + footerHeight
	width := max(620, valueX+valueWidth+padding, height)
	table := image.NewRGBA(image.Rect(0, 0, width, height))
	bodyInk := image.NewUniform(color.RGBA{R: 32, G: 43, B: 54, A: 255})
	headerInk := image.NewUniform(color.White)
	header := image.NewUniform(color.RGBA{R: 32, G: 46, B: 61, A: 255})
	alternate := image.NewUniform(color.RGBA{R: 239, G: 244, B: 249, A: 255})
	white := image.NewUniform(color.White)
	remainingBackground := image.NewUniform(color.RGBA{R: 202, G: 235, B: 221, A: 255})
	remainingInk := image.NewUniform(color.RGBA{R: 20, G: 77, B: 58, A: 255})
	expiredBackground := image.NewUniform(color.RGBA{R: 250, G: 218, B: 218, A: 255})
	expiredInk := image.NewUniform(color.RGBA{R: 124, G: 34, B: 40, A: 255})
	nearExpiryBackground := image.NewUniform(color.RGBA{R: 255, G: 235, B: 171, A: 255})
	nearExpiryInk := image.NewUniform(color.RGBA{R: 97, G: 62, B: 9, A: 255})

	draw.Draw(table, image.Rect(0, 0, width, titleHeight), white, image.Point{}, draw.Src)
	const title = "Результат проверки"
	titleBounds, _ := font.BoundString(bold, title)
	titleX := (fixed.I(width) - titleBounds.Min.X - titleBounds.Max.X) / 2
	titleY := (fixed.I(titleHeight) - titleBounds.Min.Y - titleBounds.Max.Y) / 2
	drawer := font.Drawer{Dst: table, Src: bodyInk, Face: bold, Dot: fixed.Point26_6{X: titleX, Y: titleY}}
	drawer.DrawString(title)

	draw.Draw(table, image.Rect(0, titleHeight, width, titleHeight+rowHeight), header, image.Point{}, draw.Src)
	drawer.Src = headerInk
	drawer.Dot = fixed.P(padding, titleHeight+41)
	drawer.DrawString("Показатель")
	drawer.Dot = fixed.P(valueX, titleHeight+41)
	drawer.DrawString("Значение")

	top := titleHeight + rowHeight
	for i, row := range rows {
		bottom := top + rowHeight + (len(valueLines[i])-1)*lineHeight
		background := white
		if i%2 == 0 {
			background = alternate
		}
		ink := bodyInk
		labelFace := regular
		if row.label == remainingShelfLifeLabel {
			background, ink, labelFace = remainingBackground, remainingInk, bold
			if row.value == expiredShelfLifeText {
				background, ink = expiredBackground, expiredInk
			} else if isNearExpiry(row.value) {
				background, ink = nearExpiryBackground, nearExpiryInk
			}
		}
		draw.Draw(table, image.Rect(0, top, width, bottom), background, image.Point{}, draw.Src)
		drawer.Src = ink
		drawer.Face = labelFace
		drawer.Dot = fixed.P(padding, top+41)
		drawer.DrawString(row.label)
		drawer.Face = bold
		for lineNumber, line := range valueLines[i] {
			drawer.Dot = fixed.P(valueX, top+41+lineNumber*lineHeight)
			drawer.DrawString(line)
		}
		top = bottom
	}

	catFile, err := batchCatAssets.Open(batchCatPath(remaining))
	if err != nil {
		return nil, err
	}
	defer catFile.Close()
	cat, err := png.Decode(catFile)
	if err != nil {
		return nil, err
	}
	draw.Draw(table, image.Rect(0, footerTop, width, footerTop+footerHeight), white, image.Point{}, draw.Src)
	x := (width - catSize) / 2
	y := footerTop + (footerHeight-catSize)/2
	imagedraw.CatmullRom.Scale(table, image.Rect(x, y, x+catSize, y+catSize), cat, cat.Bounds(), draw.Over, nil)

	var encoded bytes.Buffer
	if err := png.Encode(&encoded, table); err != nil {
		return nil, err
	}
	return &encoded, nil
}

func wrapTableValue(value string, face font.Face, width int) []string {
	var lines []string
	for font.MeasureString(face, value).Ceil() > width {
		cut, space := 0, 0
		for i, char := range value {
			if font.MeasureString(face, value[:i]).Ceil() > width {
				break
			}
			cut = i
			if char == ' ' {
				space = i
			}
		}
		if space > 0 {
			cut = space
		}
		if cut == 0 {
			break
		}
		lines = append(lines, value[:cut])
		value = strings.TrimLeft(value[cut:], " ")
	}
	return append(lines, value)
}

func tableFont(data []byte, size float64) (font.Face, error) {
	parsed, err := opentype.Parse(data)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(parsed, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
}
