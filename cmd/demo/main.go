package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"streamdeck"
)

var palette = []color.RGBA{
	{R: 220, G: 60, B: 60, A: 255},
	{R: 230, G: 120, B: 40, A: 255},
	{R: 220, G: 180, B: 30, A: 255},
	{R: 80, G: 190, B: 80, A: 255},
	{R: 40, G: 170, B: 170, A: 255},
	{R: 60, G: 130, B: 230, A: 255},
	{R: 120, G: 90, B: 220, A: 255},
	{R: 190, G: 70, B: 180, A: 255},
}

// 5x7 bitmap glyphs for digits '0'..'9'.
var digitGlyphs = [10][7]uint8{
	{0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E}, // 0
	{0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E}, // 1
	{0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F}, // 2
	{0x1F, 0x02, 0x04, 0x02, 0x01, 0x11, 0x0E}, // 3
	{0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02}, // 4
	{0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E}, // 5
	{0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E}, // 6
	{0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08}, // 7
	{0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E}, // 8
	{0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C}, // 9
}

func renderNumberTile(w, h, num int, bg, fg color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	s := strconv.Itoa(num)
	scale := 4
	glyphW := 5 * scale
	glyphH := 7 * scale
	gap := 4
	totalW := len(s)*glyphW + (len(s)-1)*gap
	startX := (w - totalW) / 2
	startY := (h - glyphH) / 2

	for i, ch := range s {
		d := int(ch - '0')
		if d < 0 || d > 9 {
			continue
		}
		ox := startX + i*(glyphW+gap)
		for row := 0; row < 7; row++ {
			bits := digitGlyphs[d][row]
			for col := 0; col < 5; col++ {
				if bits&(1<<(4-col)) == 0 {
					continue
				}
				rect := image.Rect(ox+col*scale, startY+row*scale, ox+(col+1)*scale, startY+(row+1)*scale)
				draw.Draw(img, rect, &image.Uniform{C: fg}, image.Point{}, draw.Src)
			}
		}
	}
	return img
}

func main() {
	probe := flag.Bool("probe", false, "run non-interactive hardware smoke test and exit")
	brightness := flag.Int("brightness", 60, "backlight brightness percentage (0..100)")
	debounceDelay := flag.Duration("debounce", 0, "optional software debounce window (e.g. 30ms)")
	debounceModeFlag := flag.String("debounce-mode", "leading", "software debounce mode: leading or settle")
	flag.Parse()

	var debounceMode streamdeck.DebounceMode
	switch *debounceModeFlag {
	case "leading":
		debounceMode = streamdeck.DebounceLeading
	case "settle":
		debounceMode = streamdeck.DebounceSettle
	default:
		log.Fatalf("invalid -debounce-mode %q (expected leading or settle)", *debounceModeFlag)
	}

	deck, err := streamdeck.OpenFirst()
	if err != nil {
		log.Fatalf("open stream deck: %v", err)
	}
	defer func() {
		_ = deck.Reset()
		_ = deck.Close()
	}()

	info := deck.Info()
	fw, err := deck.FirmwareVersion()
	if err != nil {
		log.Fatalf("get firmware version: %v", err)
	}
	sn, err := deck.SerialNumber()
	if err != nil {
		log.Fatalf("get serial number: %v", err)
	}

	fmt.Printf("Connected: %s (%s)\n", info.Model.Name, info.Path)
	fmt.Printf("VID:PID  : %04x:%04x\n", info.VendorID, info.ProductID)
	fmt.Printf("Serial   : %s\n", sn)
	fmt.Printf("Firmware : %s\n", fw)

	b := *brightness
	if b < 0 {
		b = 0
	} else if b > 100 {
		b = 100
	}
	if err := deck.SetBrightness(uint8(b)); err != nil {
		log.Fatalf("set brightness: %v", err)
	}

	m := deck.Model()
	tiles := make([][]byte, m.Keys)
	highlight := make([][]byte, m.Keys)
	for k := 0; k < m.Keys; k++ {
		bg := palette[k%len(palette)]
		normalImg := renderNumberTile(m.KeyWidth, m.KeyHeight, k, bg, color.White)
		tiles[k], err = streamdeck.EncodeKeyImage(m, normalImg, 90)
		if err != nil {
			log.Fatalf("encode tile %d: %v", k, err)
		}
		pressedImg := renderNumberTile(m.KeyWidth, m.KeyHeight, k, color.White, color.Black)
		highlight[k], err = streamdeck.EncodeKeyImage(m, pressedImg, 90)
		if err != nil {
			log.Fatalf("encode highlight %d: %v", k, err)
		}
		if err := deck.SetKeyJPEG(k, tiles[k]); err != nil {
			log.Fatalf("set key %d: %v", k, err)
		}
	}
	fmt.Printf("Uploaded %d numbered tiles.\n", m.Keys)

	if *probe {
		time.Sleep(time.Second)
		fmt.Println("Probe complete; resetting device.")
		return
	}

	fmt.Println("Listening for key events (Ctrl+C to exit)...")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	events, errs := deck.EventsWithOptions(ctx, streamdeck.EventOptions{
		Debounce: streamdeck.DebounceConfig{
			Delay: *debounceDelay,
			Mode:  debounceMode,
		},
	})
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			state := "released"
			img := tiles[ev.Key]
			if ev.Pressed {
				state = "pressed"
				img = highlight[ev.Key]
			}
			fmt.Printf("Key %2d %s\n", ev.Key, state)
			if err := deck.SetKeyJPEG(ev.Key, img); err != nil {
				log.Printf("update key %d: %v", ev.Key, err)
			}
		case err, ok := <-errs:
			if ok && err != nil {
				log.Fatalf("event loop error: %v", err)
			}
		case <-ctx.Done():
			return
		}
	}
}
