package transport

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"strings"
	"sync"
	"time"

	"tinygo.org/x/bluetooth"

	proto "github.com/kosmosoid/vson-wp9516/internal/protocol"
)

var (
	serviceUUID = bluetooth.New16BitUUID(0xFFF0)
	writeUUID   = bluetooth.New16BitUUID(0xFFF1)
	notifyUUID  = bluetooth.New16BitUUID(0xFFF4)

	adapterMu      sync.Mutex
	adapterEnabled bool
)

type Event struct {
	Event        string       `json:"event"`
	Message      string       `json:"message,omitempty"`
	Name         string       `json:"name,omitempty"`
	ID           string       `json:"id,omitempty"`
	RSSI         int          `json:"rssi,omitempty"`
	Sent         int          `json:"sent,omitempty"`
	Total        int          `json:"total,omitempty"`
	TotalLines   int          `json:"total_lines,omitempty"`
	Retries      int          `json:"retries,omitempty"`
	RequestedRow int          `json:"requested_row,omitempty"`
	WidthMM      int          `json:"width_mm,omitempty"`
	WidthDots    int          `json:"width_dots,omitempty"`
	Busy         bool         `json:"busy,omitempty"`
	Errors       []int        `json:"errors,omitempty"`
	HasError     bool         `json:"has_error,omitempty"`
	HWVersion    string       `json:"hw_version,omitempty"`
	RawHex       string       `json:"raw_hex,omitempty"`
	Devices      []ScanDevice `json:"devices,omitempty"`
}

type ScanDevice struct {
	Name string `json:"name"`
	ID   string `json:"id"`
	RSSI int    `json:"rssi"`
}

type PrintParams struct {
	Device    string
	WidthDots int
	Density   int
	PaperType int
	LabelMM   float64
	GapMM     float64
	Copies    int
	Timeout   float64
}

func EnsureAdapter() error {
	_, err := ensureAdapter()
	return err
}

func ensureAdapter() (*bluetooth.Adapter, error) {
	adapterMu.Lock()
	defer adapterMu.Unlock()
	a := bluetooth.DefaultAdapter
	if !adapterEnabled {
		if err := a.Enable(); err != nil {
			return nil, fmt.Errorf("failed to enable Bluetooth adapter: %w", err)
		}
		adapterEnabled = true
	}
	return a, nil
}

func isVSONPrinterName(name string) bool {
	return strings.HasPrefix(name, "9516#") ||
		strings.HasPrefix(name, "9529") ||
		strings.HasPrefix(name, "9528") ||
		strings.HasPrefix(name, "9510") ||
		strings.HasPrefix(name, "9520")
}

// Scan discovers nearby VSON WP95xx Bluetooth LE printers across macOS, Linux, and Windows.
func Scan(timeout float64) ([]ScanDevice, error) {
	if timeout <= 0 {
		timeout = 5.0
	}
	adapter, err := ensureAdapter()
	if err != nil {
		return nil, err
	}

	var mu sync.Mutex
	found := make(map[string]ScanDevice)

	timer := time.AfterFunc(time.Duration(timeout*float64(time.Second)), func() {
		_ = adapter.StopScan()
	})
	defer timer.Stop()

	err = adapter.Scan(func(a *bluetooth.Adapter, res bluetooth.ScanResult) {
		name := res.LocalName()
		if !isVSONPrinterName(name) {
			return
		}
		id := res.Address.String()
		mu.Lock()
		found[id] = ScanDevice{Name: name, ID: id, RSSI: int(res.RSSI)}
		mu.Unlock()
	})
	if err != nil {
		return nil, fmt.Errorf("BLE scan failed: %w", err)
	}

	mu.Lock()
	defer mu.Unlock()
	out := make([]ScanDevice, 0, len(found))
	for _, d := range found {
		out = append(out, d)
	}
	return out, nil
}

func findTarget(adapter *bluetooth.Adapter, prefix string, timeoutSec float64) (bluetooth.ScanResult, error) {
	if prefix == "" {
		prefix = proto.DefaultNamePrefix
	}
	if timeoutSec <= 0 {
		timeoutSec = 10.0
	}

	var (
		mu       sync.Mutex
		matched  bool
		result   bluetooth.ScanResult
		stopOnce sync.Once
	)
	stop := func() {
		stopOnce.Do(func() { _ = adapter.StopScan() })
	}

	timer := time.AfterFunc(time.Duration(timeoutSec*float64(time.Second)), stop)
	defer timer.Stop()

	err := adapter.Scan(func(a *bluetooth.Adapter, res bluetooth.ScanResult) {
		name := res.LocalName()
		addr := res.Address.String()
		if (name != "" && strings.HasPrefix(name, prefix)) || strings.EqualFold(addr, prefix) {
			mu.Lock()
			if !matched {
				matched = true
				result = res
				mu.Unlock()
				stop()
				return
			}
			mu.Unlock()
		}
	})
	if err != nil {
		return bluetooth.ScanResult{}, fmt.Errorf("BLE scan error: %w", err)
	}
	if !matched {
		return bluetooth.ScanResult{}, fmt.Errorf("printer '%s' not found; make sure it is powered on and disconnected from phone apps", prefix)
	}
	return result, nil
}

type bleSession struct {
	dev      bluetooth.Device
	name     string
	writeCh  bluetooth.DeviceCharacteristic
	notifyCh bluetooth.DeviceCharacteristic

	replies chan []byte

	flowMu        sync.Mutex
	paused        bool
	resumeCh      chan struct{}
	retransmitRow int // -1 when none
}

func openSession(devicePrefix string, timeoutSec float64, onEvent func(Event)) (*bleSession, error) {
	adapter, err := ensureAdapter()
	if err != nil {
		return nil, err
	}
	res, err := findTarget(adapter, devicePrefix, timeoutSec)
	if err != nil {
		return nil, err
	}

	name := res.LocalName()
	if name == "" {
		name = res.Address.String()
	}
	if onEvent != nil {
		onEvent(Event{Event: "connecting", Name: name, ID: res.Address.String(), RSSI: int(res.RSSI)})
	}

	dev, err := adapter.Connect(res.Address, bluetooth.ConnectionParams{})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to %s: %w", name, err)
	}

	svcs, err := dev.DiscoverServices([]bluetooth.UUID{serviceUUID})
	if err != nil || len(svcs) == 0 {
		_ = dev.Disconnect()
		return nil, fmt.Errorf("service 0xFFF0 not found on %s: %v", name, err)
	}

	chars, err := svcs[0].DiscoverCharacteristics([]bluetooth.UUID{writeUUID, notifyUUID})
	if err != nil || len(chars) < 2 {
		_ = dev.Disconnect()
		return nil, fmt.Errorf("characteristics 0xFFF1/0xFFF4 not found on %s: %v", name, err)
	}

	s := &bleSession{
		dev:           dev,
		name:          name,
		writeCh:       chars[0],
		notifyCh:      chars[1],
		replies:       make(chan []byte, 64),
		retransmitRow: -1,
	}

	err = s.notifyCh.EnableNotifications(func(buf []byte) {
		if len(buf) == 0 {
			return
		}
		cp := make([]byte, len(buf))
		copy(cp, buf)
		op := cp[0]

		switch op {
		case 0xa7:
			s.flowMu.Lock()
			if !s.paused {
				s.paused = true
				s.resumeCh = make(chan struct{})
			}
			s.flowMu.Unlock()
			return
		case 0xa8:
			s.flowMu.Lock()
			if s.paused {
				s.paused = false
				if s.resumeCh != nil {
					close(s.resumeCh)
					s.resumeCh = nil
				}
			}
			s.flowMu.Unlock()
			return
		case 0xa4:
			if len(cp) >= 3 {
				reqRow := int(binary.LittleEndian.Uint16(cp[1:3]))
				s.flowMu.Lock()
				s.retransmitRow = reqRow
				s.flowMu.Unlock()
			}
		}

		select {
		case s.replies <- cp:
		default:
			// Drop oldest stale reply if channel full
			select {
			case <-s.replies:
			default:
			}
			s.replies <- cp
		}
	})
	if err != nil {
		_ = dev.Disconnect()
		return nil, fmt.Errorf("failed to enable notifications on 0xFFF4: %w", err)
	}

	return s, nil
}

func (s *bleSession) close() {
	_ = s.dev.Disconnect()
}

func (s *bleSession) write(data []byte) error {
	_, err := s.writeCh.WriteWithoutResponse(data)
	return err
}

func (s *bleSession) request(payload []byte, opcodes []byte, timeout time.Duration) ([]byte, error) {
	// Drain stale replies
	for {
		select {
		case <-s.replies:
		default:
			goto send
		}
	}
send:
	if err := s.write(payload); err != nil {
		return nil, err
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		select {
		case r := <-s.replies:
			if len(r) == 0 {
				continue
			}
			for _, want := range opcodes {
				if r[0] == want {
					return r, nil
				}
			}
		case <-deadline.C:
			return nil, fmt.Errorf("no reply from printer for opcode 0x%02x", payload[0])
		}
	}
}

func (s *bleSession) waitIfPaused(timeout time.Duration) error {
	s.flowMu.Lock()
	if !s.paused {
		s.flowMu.Unlock()
		return nil
	}
	ch := s.resumeCh
	s.flowMu.Unlock()

	select {
	case <-ch:
		return nil
	case <-time.After(timeout):
		return errors.New("printer paused buffer (0xa7) and never resumed")
	}
}

func (s *bleSession) takeRetransmit() (int, bool) {
	s.flowMu.Lock()
	defer s.flowMu.Unlock()
	if s.retransmitRow < 0 {
		return 0, false
	}
	r := s.retransmitRow
	s.retransmitRow = -1
	return r, true
}

func parseInfo(raw []byte, name string) (*proto.PrinterInfo, error) {
	if len(raw) < 10 || raw[0] != 0x01 {
		return nil, fmt.Errorf("invalid status reply: %s", hex.EncodeToString(raw))
	}
	wMM := int(binary.LittleEndian.Uint16(raw[1:3]))
	wDots := int(binary.LittleEndian.Uint16(raw[3:5]))
	busy := raw[5] != 0
	errs := []int{int(raw[6]), int(raw[7]), int(raw[8]), int(raw[9])}
	hasErr := errs[0] != 0 || errs[1] != 0 || errs[2] != 0 || errs[3] != 0
	hwVer := ""
	if len(raw) >= 12 {
		hwVer = fmt.Sprintf("%02x%02x", raw[10], raw[11])
	}
	hexParts := make([]string, len(raw))
	for i, b := range raw {
		hexParts[i] = fmt.Sprintf("%02x", b)
	}
	return &proto.PrinterInfo{
		Name:      name,
		WidthMM:   wMM,
		WidthDots: wDots,
		Busy:      busy,
		Errors:    errs,
		HasError:  hasErr,
		HWVersion: hwVer,
		RawHex:    strings.Join(hexParts, " "),
	}, nil
}

func (s *bleSession) getInfo() (*proto.PrinterInfo, error) {
	raw, err := s.request([]byte{0x01}, []byte{0x01}, 4*time.Second)
	if err != nil {
		return nil, err
	}
	return parseInfo(raw, s.name)
}

func rowDarkRatio(row []byte) float64 {
	total := 0
	for _, b := range row {
		total += bits.OnesCount8(b)
	}
	return float64(total) / float64(len(row)*8)
}

// GetInfo connects to the printer and returns its hardware width, state, and error flags.
func GetInfo(device string, timeout float64) (*proto.PrinterInfo, error) {
	s, err := openSession(device, timeout, nil)
	if err != nil {
		return nil, err
	}
	defer s.close()
	return s.getInfo()
}

// PrintRaw streams a packed 1-bit MSB-first raster bitmap to the printer over BLE.
func PrintRaw(rawBitmap []byte, p PrintParams, onEvent func(Event)) (*Event, error) {
	if p.Device == "" {
		p.Device = proto.DefaultNamePrefix
	}
	if p.WidthDots <= 0 {
		p.WidthDots = proto.DefaultWidthDots
	}
	if p.Density <= 0 {
		p.Density = proto.DefaultDensity
	}
	if p.PaperType <= 0 {
		p.PaperType = 1
	}
	if p.Copies <= 0 {
		p.Copies = 1
	}
	if p.Timeout <= 0 {
		p.Timeout = 15.0
	}

	stride := p.WidthDots / 8
	totalLines := len(rawBitmap) / stride
	if totalLines <= 0 {
		return nil, errors.New("empty bitmap payload")
	}

	s, err := openSession(p.Device, p.Timeout, onEvent)
	if err != nil {
		return nil, err
	}
	defer s.close()

	info, err := s.getInfo()
	if err != nil {
		return nil, err
	}
	if onEvent != nil {
		onEvent(Event{
			Event: "info", Name: info.Name, WidthMM: info.WidthMM, WidthDots: info.WidthDots,
			Busy: info.Busy, Errors: info.Errors, HasError: info.HasError, HWVersion: info.HWVersion, RawHex: info.RawHex,
		})
	}
	if info.WidthDots != p.WidthDots {
		return nil, fmt.Errorf("bitmap width (%d dots) != printer width (%d dots)", p.WidthDots, info.WidthDots)
	}

	// Reset job and verify idle + no errors
	if _, err := s.request([]byte{0x04}, []byte{0x04}, 3*time.Second); err != nil {
		return nil, fmt.Errorf("reset failed: %w", err)
	}
	time.Sleep(250 * time.Millisecond)

	info2, err := s.getInfo()
	if err != nil {
		return nil, err
	}
	if info2.HasError {
		return nil, fmt.Errorf("printer reports an error (out of paper / cover open / overheated): %v", info2.Errors)
	}
	if info2.Busy {
		return nil, errors.New("printer is currently busy")
	}

	// Send job header
	hdr, err := proto.BuildJobHeader(totalLines, p.Density, p.PaperType, p.LabelMM, p.GapMM, p.Copies)
	if err != nil {
		return nil, err
	}
	_, _ = s.takeRetransmit()
	ack, err := s.request(hdr, []byte{0xa4, 0xa5}, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("job header rejected: %w", err)
	}
	bufLines := 149
	if ack[0] == 0xa5 && len(ack) >= 3 {
		if b := int(binary.LittleEndian.Uint16(ack[1:3])); b > 0 {
			bufLines = b
		}
	}
	_, _ = s.takeRetransmit()

	if onEvent != nil {
		onEvent(Event{Event: "started", TotalLines: totalLines})
	}
	time.Sleep(400 * time.Millisecond)

	// Stream raster rows with heat-aware pacing and automatic 0xa4 retransmission
	pkt := make([]byte, 4+stride)
	pkt[0] = 0x03
	pkt[3] = 0x01

	row := 0
	extraDelay := 0 * time.Millisecond
	retries := 0

	for row < totalLines {
		if err := s.waitIfPaused(30 * time.Second); err != nil {
			return nil, err
		}
		if reqRow, ok := s.takeRetransmit(); ok {
			retries++
			if retries > 50 {
				return nil, errors.New("too many retransmit requests (0xa4) from printer")
			}
			if onEvent != nil {
				onEvent(Event{Event: "retransmit", RequestedRow: reqRow, Retries: retries})
			}
			if reqRow < totalLines {
				row = reqRow
			}
			if extraDelay < 14*time.Millisecond {
				extraDelay += 3 * time.Millisecond
			}
			time.Sleep(300 * time.Millisecond)
			continue
		}

		rowSlice := rawBitmap[row*stride : (row+1)*stride]
		pkt[1] = byte(row & 0xff)
		pkt[2] = byte((row >> 8) & 0xff)
		copy(pkt[4:], rowSlice)

		if err := s.write(pkt); err != nil {
			return nil, fmt.Errorf("BLE write failed at row %d: %w", row, err)
		}
		row++

		if onEvent != nil && (row%40 == 0 || row == totalLines) {
			onEvent(Event{Event: "progress", Sent: row, Total: totalLines})
		}

		// Prime first ~70 lines quickly so stepper motor starts smoothly without starving
		dark := rowDarkRatio(rowSlice)
		var baseDelay time.Duration
		if row < min(70, bufLines/2) {
			baseDelay = 10 * time.Millisecond
		} else if dark < 0.10 {
			baseDelay = 16 * time.Millisecond
		} else if dark < 0.35 {
			baseDelay = 20 * time.Millisecond
		} else {
			baseDelay = 25 * time.Millisecond
		}
		time.Sleep(baseDelay + extraDelay)
	}

	// Poll completion (also catch any late 0xa4 retransmit request)
	time.Sleep(1200 * time.Millisecond)
	for attempt := 0; attempt < 150; attempt++ {
		if reqRow, ok := s.takeRetransmit(); ok && reqRow < totalLines {
			retries++
			if retries > 50 {
				return nil, errors.New("too many late retransmit requests (0xa4)")
			}
			for r := reqRow; r < totalLines; r++ {
				pkt[1] = byte(r & 0xff)
				pkt[2] = byte((r >> 8) & 0xff)
				copy(pkt[4:], rawBitmap[r*stride:(r+1)*stride])
				if err := s.write(pkt); err != nil {
					return nil, err
				}
				time.Sleep(24 * time.Millisecond)
			}
			time.Sleep(1000 * time.Millisecond)
			continue
		}

		st, err := s.getInfo()
		if err != nil {
			if attempt > 6 {
				return nil, err
			}
			time.Sleep(700 * time.Millisecond)
			continue
		}
		if st.HasError {
			return nil, fmt.Errorf("printer error during print: %v", st.Errors)
		}
		if !st.Busy {
			done := &Event{Event: "done", TotalLines: totalLines, Retries: retries}
			if onEvent != nil {
				onEvent(*done)
			}
			return done, nil
		}
		time.Sleep(700 * time.Millisecond)
	}

	return nil, errors.New("timed out waiting for print completion")
}

// Feed advances blank thermal paper by the requested millimeters.
func Feed(mm float64, device string) (*Event, error) {
	if mm <= 0 {
		mm = 15.0
	}
	lines := int(math.Round(mm * proto.DotsPerMM))
	if lines < 12 {
		lines = 12
	}
	raw := make([]byte, lines*(proto.DefaultWidthDots/8))
	return PrintRaw(raw, PrintParams{
		Device:    device,
		WidthDots: proto.DefaultWidthDots,
		Density:   20,
		PaperType: 1,
	}, nil)
}
