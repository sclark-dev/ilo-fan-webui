// SPDX-FileCopyrightText: 2026 Shane Clark
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package fans applies fan speeds and waits for iLO readings to match.
package fans

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ilo-fan-webui/internal/ilo"
)

const (
	defaultPollInterval = 500 * time.Millisecond
	defaultWaitTimeout  = 30 * time.Second
)

var (
	// ErrUnknownFan reports a requested fan name that iLO does not return.
	ErrUnknownFan = errors.New("unknown fan")
	// ErrSpeedOutOfRange reports a percentage outside the allowed range.
	ErrSpeedOutOfRange = errors.New("fan speed out of range")
)

// Reader fetches current fan readings.
type Reader interface {
	Fans(ctx context.Context) (ilo.Fans, error)
}

// Options controls speed limits and polling behavior.
type Options struct {
	MinSpeed     int
	PollInterval time.Duration
	WaitTimeout  time.Duration
}

// Service reads fan speeds and updates them over the patched SSH interface.
type Service struct {
	reader       Reader
	runner       ilo.CommandRunner
	minSpeed     int
	pollInterval time.Duration
	waitTimeout  time.Duration
}

// NewService creates a fan service.
func NewService(reader Reader, runner ilo.CommandRunner, opts Options) *Service {
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	waitTimeout := opts.WaitTimeout
	if waitTimeout <= 0 {
		waitTimeout = defaultWaitTimeout
	}
	return &Service{
		reader:       reader,
		runner:       runner,
		minSpeed:     opts.MinSpeed,
		pollInterval: pollInterval,
		waitTimeout:  waitTimeout,
	}
}

// Fans returns the current fan readings.
func (s *Service) Fans(ctx context.Context) (ilo.Fans, error) {
	fans, err := s.reader.Fans(ctx)
	if err != nil {
		return nil, fmt.Errorf("read fan speeds: %w", err)
	}
	return fans, nil
}

// ApplyAll sets every fan to the same percentage.
func (s *Service) ApplyAll(ctx context.Context, speed int) (ilo.Fans, error) {
	if err := s.validateSpeed(speed); err != nil {
		return nil, err
	}

	current, err := s.reader.Fans(ctx)
	if err != nil {
		return nil, fmt.Errorf("read fan speeds: %w", err)
	}

	speeds := make(map[string]int, len(current))
	for _, fan := range current {
		speeds[fan.Name] = speed
	}
	return s.applyFrom(ctx, current, speeds)
}

// Apply sets per-fan percentages and waits until readings match.
// Speeds must use the fan names returned by the iLO thermal endpoint.
func (s *Service) Apply(ctx context.Context, speeds map[string]int) (ilo.Fans, error) {
	if err := s.validateSpeeds(speeds); err != nil {
		return nil, err
	}

	current, err := s.reader.Fans(ctx)
	if err != nil {
		return nil, fmt.Errorf("read fan speeds: %w", err)
	}
	return s.applyFrom(ctx, current, speeds)
}

func (s *Service) applyFrom(ctx context.Context, current ilo.Fans, speeds map[string]int) (ilo.Fans, error) {
	if err := s.validateSpeeds(speeds); err != nil {
		return nil, err
	}

	for name := range speeds {
		if _, ok := current.Index(name); !ok {
			return nil, fmt.Errorf("%w: %q", ErrUnknownFan, name)
		}
	}

	commands := make([]string, 0, len(speeds)*2)
	for index, fan := range current {
		speed, ok := speeds[fan.Name]
		if !ok || speed == fan.Reading {
			continue
		}
		commands = append(commands, fanCommands(index, speed)...)
	}

	if len(commands) == 0 {
		return current, nil
	}

	if err := s.runner.RunAll(ctx, commands); err != nil {
		return nil, fmt.Errorf("run fan commands: %w", err)
	}

	return s.waitForSpeeds(ctx, speeds)
}

func (s *Service) waitForSpeeds(ctx context.Context, speeds map[string]int) (ilo.Fans, error) {
	ctx, cancel := context.WithTimeout(ctx, s.waitTimeout)
	defer cancel()

	timer := time.NewTimer(0)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for fan speeds: %w", ctx.Err())
		case <-timer.C:
		}

		current, err := s.reader.Fans(ctx)
		if err != nil {
			return nil, fmt.Errorf("read fan speeds: %w", err)
		}
		if speedsMatch(current, speeds) {
			return current, nil
		}

		timer.Reset(s.pollInterval)
	}
}

func speedsMatch(fans ilo.Fans, speeds map[string]int) bool {
	for name, want := range speeds {
		index, ok := fans.Index(name)
		if !ok || fans[index].Reading != want {
			return false
		}
	}
	return true
}

func (s *Service) validateSpeeds(speeds map[string]int) error {
	for _, speed := range speeds {
		if err := s.validateSpeed(speed); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) validateSpeed(speed int) error {
	if speed < s.minSpeed || speed > 100 {
		return fmt.Errorf("%w: %d must be between %d and 100", ErrSpeedOutOfRange, speed, s.minSpeed)
	}
	return nil
}

func fanCommands(index, speed int) []string {
	raw := (speed*255 + 99) / 100
	return []string{
		fmt.Sprintf("fan p %d max %d", index, raw),
		fmt.Sprintf("fan p %d min 255", index),
	}
}
