package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/drivers"
	_ "gitlab.com/gomidi/midi/v2/drivers/rtmididrv"
)

func main() {
	var (
		confPlace = flag.String("config", "default.conf", "configulation file")
	)
	flag.Parse()

	sigint := make(chan os.Signal, 1)
	signal.Notify(sigint, os.Interrupt)

	f, err := os.Open(*confPlace)
	if err != nil {
		log.Fatal(err)
	}
	b, err := parseConfigFile(f)
	if err != nil {
		log.Fatal(err)
	}
	if len(b.ports) == 0 {
		log.Fatal("no MIDI ports defined in config")
	}
	mi := newMapperInstance()

	inputPortName, ok := b.ports[0]
	if !ok {
		log.Fatal("no input port defined at index 0 in config")
	}
	fmt.Println(inputPortName)
	in, err := midi.FindInPort(inputPortName)
	if err != nil {
		log.Fatal(err)
	}
	for os, pn := range b.ports {
		if os == 0 {
			continue
		}
		do, err := midi.FindOutPort(pn)
		if err != nil {
			log.Fatal(err)
		}
		mi.outp[os] = do
	}

	inP := 0
	_, err = midi.ListenTo(in, func(msg midi.Message, timestampms int32) {
		var bt []byte
		var ch, key, vel, pg uint8
		var ctrl, val uint8
		var bend int16
		switch {
		case msg.GetProgramChange(&ch, &pg):
			if err := routeMIDIMessage(b, mi, uint8(inP), ch, msg); err != nil {
				log.Fatal(err)
			}
		case msg.GetControlChange(&ch, &ctrl, &val):
			if err := routeMIDIMessage(b, mi, uint8(inP), ch, msg); err != nil {
				log.Fatal(err)
			}
		case msg.GetSysEx(&bt):
			for i, ou := range mi.outp {
				if i == uint8(inP) {
					continue
				}
				f, err := midi.SendTo(ou)
				if err != nil {
					log.Fatal(err)
				}
				f(msg)
			}
		case msg.GetNoteOn(&ch, &key, &vel):
			if err := routeMIDIMessage(b, mi, uint8(inP), ch, msg); err != nil {
				log.Fatal(err)
			}
		case msg.GetNoteOff(&ch, &key, &vel):
			if err := routeMIDIMessage(b, mi, uint8(inP), ch, msg); err != nil {
				log.Fatal(err)
			}
		case msg.GetPitchBend(&ch, &bend, nil):
			if err := routeMIDIMessage(b, mi, uint8(inP), ch, msg); err != nil {
				log.Fatal(err)
			}
		}

	})

	if err != nil {
		log.Fatal(err)
	}
	<-sigint
}

func newMapperInstance() mapperInstance {
	return mapperInstance{
		inp:  make(map[uint8]drivers.In),
		outp: make(map[uint8]drivers.Out),
	}
}

type mapperInstance struct {
	inp  map[uint8]drivers.In
	outp map[uint8]drivers.Out
}

type midiMap struct {
	Port    uint8
	Channel uint8
}

type balancerConfig struct {
	ports   map[uint8]string
	mapping map[midiMap]midiMap
}

func newBalancerConfig() balancerConfig {
	return balancerConfig{
		ports:   make(map[uint8]string),
		mapping: make(map[midiMap]midiMap),
	}
}

func routeMIDIMessage(b balancerConfig, mi mapperInstance, inPort uint8, channel uint8, msg midi.Message) error {
	midiin := midiMap{Port: inPort, Channel: channel}
	mm, ok := b.mapping[midiin]
	if !ok {
		return fmt.Errorf("no mapping for port %d channel %d", inPort, channel)
	}
	out, ok := mi.outp[mm.Port]
	if !ok {
		return fmt.Errorf("no output port configured for port %d", mm.Port)
	}
	f, err := midi.SendTo(out)
	if err != nil {
		return err
	}
	f(msg)
	return nil
}

func parseConfigFile(r io.Reader) (balancerConfig, error) {
	b := newBalancerConfig()
	sc := bufio.NewScanner(r)

	var (
		parsePorts   = 0
		parseMapping = 1
	)

	parseMode := parsePorts
	for sc.Scan() {
		s := strings.TrimSpace(sc.Text())
		if s == "" {
			if parseMode == parsePorts {
				parseMode = parseMapping
			}
			continue
		}

		if parseMode == parsePorts {
			bef, aft, ok := strings.Cut(s, " ")
			if !ok {
				return b, fmt.Errorf("invalid port line: %q", s)
			}
			bef = strings.TrimSpace(bef)
			aft = strings.TrimSpace(aft)
			befI, err := strconv.Atoi(bef)
			if err != nil {
				return b, fmt.Errorf("invalid port id %q: %w", bef, err)
			}
			if aft == "" {
				return b, fmt.Errorf("missing port name for port %d", befI)
			}
			b.ports[uint8(befI)] = aft
			continue
		}

		bef, aft, ok := strings.Cut(s, "->")
		if !ok {
			return b, fmt.Errorf("invalid mapping line: %q", s)
		}
		bef = strings.TrimSpace(bef)
		aft = strings.TrimSpace(aft)
		inPs, inCs, ok := strings.Cut(bef, ",")
		if !ok {
			return b, fmt.Errorf("invalid input mapping: %q", bef)
		}
		outPs, outCs, ok := strings.Cut(aft, ",")
		if !ok {
			return b, fmt.Errorf("invalid output mapping: %q", aft)
		}
		inP, err := strconv.Atoi(strings.TrimSpace(inPs))
		if err != nil {
			return b, fmt.Errorf("invalid input port %q: %w", inPs, err)
		}
		inC, err := strconv.Atoi(strings.TrimSpace(inCs))
		if err != nil {
			return b, fmt.Errorf("invalid input channel %q: %w", inCs, err)
		}
		outP, err := strconv.Atoi(strings.TrimSpace(outPs))
		if err != nil {
			return b, fmt.Errorf("invalid output port %q: %w", outPs, err)
		}
		outC, err := strconv.Atoi(strings.TrimSpace(outCs))
		if err != nil {
			return b, fmt.Errorf("invalid output channel %q: %w", outCs, err)
		}
		b.mapping[midiMap{Port: uint8(inP), Channel: uint8(inC)}] = midiMap{Port: uint8(outP), Channel: uint8(outC)}
	}

	if err := sc.Err(); err != nil {
		return b, err
	}
	return b, nil
}
