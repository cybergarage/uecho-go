// Copyright (C) 2018 The uecho-go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package echonet

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/cybergarage/uecho-go/net/echonet/protocol"
)

const (
	// TIDMin is the minimum value of transaction ID.
	TIDMin = 0
	// TIDMax is the maximum value of transaction ID.
	TIDMax = 65535
	// DefaultResponseTimeout is the default timeout value to wait for a response message.
	DefaultResponseTimeout = time.Duration(3) * time.Second
)

// ControllerOption is a function that configures a controller.
type ControllerOption func(*controller)

// Controller represents the Echonet controller.
type Controller interface {
	// SetListener sets a listener to receive the Echonet messages.
	SetListener(ControllerListener)
	// Addresses returns the local addresses that this controller is bound to.
	Addresses() []string
	// Search searches echonet nodes until the context is done.
	Search(ctx context.Context) error
	// Nodes returns discovered nodes.
	Nodes() []Node
	// LookupNode returns a node which has the specified address.
	LookupNode(addr string) (Node, bool)
	// SendMessage sends a message to the node.
	SendMessage(ctx context.Context, dstNode Node, msg Message) error
	// PostMessage posts a message to the node, and wait the response message.
	PostMessage(ctx context.Context, dstNode Node, msg Message) (Message, error)
	// Start starts the controller.
	Start() error
	// Stop stops the controller.
	Stop() error
}

type controller struct {
	*localNode
	discoveryMu        sync.RWMutex
	foundNodes         []Node
	controllerListener ControllerListener
}

// WithControllerConfig sets a configuration to the controller.
func WithControllerConfig(cfg Config) ControllerOption {
	return func(ctrl *controller) {
		ctrl.SetConfig(cfg)
	}
}

// NewController returns a new controller.
func NewController(opts ...ControllerOption) Controller {
	return newController(opts...)
}

func newController(opts ...ControllerOption) *controller {
	ctrl := &controller{
		localNode:          newLocalNode(),
		foundNodes:         make([]Node, 0),
		controllerListener: nil,
	}
	ctrl.localNode.SetListener(ctrl)
	for _, opt := range opts {
		opt(ctrl)
	}
	return ctrl
}

// SetListener sets a listener to receive the Echonet messages.
func (ctrl *controller) SetListener(l ControllerListener) {
	ctrl.discoveryMu.Lock()
	ctrl.controllerListener = l
	ctrl.discoveryMu.Unlock()
}

// Nodes returns found nodes.
func (ctrl *controller) Nodes() []Node {
	ctrl.discoveryMu.RLock()
	defer ctrl.discoveryMu.RUnlock()
	return slices.Clone(ctrl.foundNodes)
}

// LookupNode returns a node which has the specified address.
func (ctrl *controller) LookupNode(addr string) (Node, bool) {
	for _, node := range ctrl.Nodes() {
		if node.Address() == addr {
			return node, true
		}
	}
	return nil, false
}

// SearchAllObjectsWithESV searches all specified objects.
func (ctrl *controller) SearchAllObjectsWithESV(esv protocol.ESV) error {
	msg := newSearchMessage()
	msg.SetESV(esv)
	return ctrl.AnnounceMessage(msg)
}

// SearchAllObjects searches all objects.
func (ctrl *controller) SearchAllObjects() error {
	return ctrl.SearchAllObjectsWithESV(protocol.ESVReadRequest)
}

// SearchObjectWithESV searches a specified object.
func (ctrl *controller) SearchObjectWithESV(code ObjectCode, esv protocol.ESV) error {
	msg := newSearchMessage()
	msg.SetESV(esv)
	msg.SetDEOJ(code)
	return ctrl.AnnounceMessage(msg)
}

// SearchObject searches a specified object.
func (ctrl *controller) SearchObject(code ObjectCode) error {
	return ctrl.SearchObjectWithESV(code, protocol.ESVReadRequest)
}

// Search searches echonet nodes until the context is done.
func (ctrl *controller) Search(ctx context.Context) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultResponseTimeout)
		defer cancel()
	}
	err := ctrl.SearchAllObjects()
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
			time.Sleep(time.Millisecond * 200)
		}
	}
}

// Clear clears all found nodes.
func (ctrl *controller) Clear() error {
	ctrl.discoveryMu.Lock()
	defer ctrl.discoveryMu.Unlock()
	ctrl.foundNodes = make([]Node, 0)
	return nil
}

// Start starts the controller.
func (ctrl *controller) Start() error {
	if err := ctrl.Clear(); err != nil {
		return err
	}
	if err := ctrl.localNode.Start(); err != nil {
		return err
	}
	return nil
}

// Stop stop the controller.
func (ctrl *controller) Stop() error {
	if err := ctrl.localNode.Stop(); err != nil {
		return err
	}
	return nil
}
