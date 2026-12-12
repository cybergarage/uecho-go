// Copyright (C) 2018 The uecho-go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package echonet

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/cybergarage/go-logger/log"
	"github.com/cybergarage/uecho-go/net/echonet/protocol"
)

const (
	testControllerNodeCount = 10
)

type testController struct {
	Controller

	foundTestNodeCount int
}

func newTestController(opts ...ControllerOption) *testController {
	ctrl := &testController{
		Controller:         NewController(opts...),
		foundTestNodeCount: 0,
	}
	ctrl.SetListener(ctrl)
	return ctrl
}

func (ctrl *testController) ControllerMessageReceived(*protocol.Message) {

}

func (ctrl *testController) ControllerNewNodeFound(node Node) {
	_, err := node.LookupObject(testLightDeviceCode)
	if err != nil {
		return
	}

	ctrl.foundTestNodeCount++
}

func TestNewController(t *testing.T) {
	ctrl := NewController(
		WithControllerConfig(newTestDefaultConfig()),
	)

	err := ctrl.Start()
	if err != nil {
		t.Error(err)
	}

	err = ctrl.Search(context.Background())
	if err != nil {
		t.Error(err)
	}

	// time.Sleep(time.Second * 120)

	err = ctrl.Stop()
	if err != nil {
		t.Error(err)
	}
}

func testControllerSearchWithConfig(t *testing.T, config Config) {
	t.Helper()

	// Start a controller

	ctrl := newTestController(
		WithControllerConfig(config),
	)
	err := ctrl.Start()
	if err != nil {
		t.Error(err)
		return
	}
	defer ctrl.Stop()

	// Create test nodes

	nodes := make([]*testLocalNode, testControllerNodeCount)
	for n := range testControllerNodeCount {
		node, err := newTestSampleNode(config)
		if err != nil {
			t.Error(err)
			return
		}
		nodes[n] = node
	}

	// Start a test node

	for _, node := range nodes {
		err := node.Start()
		if err != nil {
			t.Error(err)
			return
		}
		defer node.Stop()
	}

	// Search nodes

	err = ctrl.Search(context.Background())
	if err != nil {
		t.Error(err)
		return
	}

	time.Sleep(time.Millisecond * 200 * testControllerNodeCount)

	// Check a found device by the listener

	if ctrl.foundTestNodeCount < testControllerNodeCount {
		if ctrl.foundTestNodeCount == 0 {
			t.Errorf("Any nodes are not found (%d < %d)", ctrl.foundTestNodeCount, testControllerNodeCount)
			return
		}
		t.Skipf("%d < %d", ctrl.foundTestNodeCount, testControllerNodeCount)
	}

	if ctrl.foundTestNodeCount != testControllerNodeCount {
		for foundNodeIdx, foundNode := range ctrl.Nodes() {
			isTestNode := false
			for _, node := range nodes {
				if node.Equals(foundNode) {
					isTestNode = true
					break
				}
			}

			if !isTestNode {
				t.Skipf("[%d] %s:%d is an unknow node", foundNodeIdx, foundNode.Address(), foundNode.Port())
			}
		}
	}

	// Send read / write request (post)

	for foundNodeIdx, foundNode := range ctrl.Nodes() {
		isTestNode := false
		for _, node := range nodes {
			if node.Equals(foundNode) {
				isTestNode = true
				break
			}
		}

		if !isTestNode {
			t.Skipf("[%d] %s:%d is an unknow node", foundNodeIdx, foundNode.Address(), foundNode.Port())
			continue
		}

		// Skip other Echonet nodes
		_, err := foundNode.LookupDevice(testLightDeviceCode)
		if err != nil {
			continue
		}
		for n := range testNodeRequestCount {
			var lastLightPowerStatus byte
			if (n % 2) == 0 {
				lastLightPowerStatus = testLightPropertyPowerOn
			} else {
				lastLightPowerStatus = testLightPropertyPowerOff
			}

			// WriteRead

			time.Sleep(testNodeRequestSleep)

			prop := NewProperty(
				WithPropertyCode(testLightPropertyPowerCode),
			)
			prop.SetData([]byte{lastLightPowerStatus})
			reqMsg := NewMessage(
				WithMessageDEOJ(testLightDeviceCode),
				WithMessageESV(protocol.ESVWriteReadRequest),
				WithMessageProperties(prop),
			)
			resMsg, err := ctrl.PostMessage(context.Background(), foundNode, reqMsg)
			if err != nil {
				t.Errorf("[%d] %s:%d is not responding", foundNodeIdx, foundNode.Address(), foundNode.Port())
				t.Error(err)
				return
			}
			if err := localNodeCheckResponseMessagePowerStatus(reqMsg, resMsg, lastLightPowerStatus); err != nil {
				t.Error(err)
				return
			}
		}
	}
}

func TestController(t *testing.T) {
	log.EnableStdoutDebug(true)
	defer log.EnableStdoutDebug(false)

	t.Run("Default", func(t *testing.T) {
		conf := newTestDefaultConfig()
		conf.TransportConfig().SetConnectionTimeout(testNodeRequestTimeout)
		testControllerSearchWithConfig(t, conf)
	})

	t.Run("TCPEnabled", func(t *testing.T) {
		conf := newTestDefaultConfig()
		conf.TransportConfig().SetConnectionTimeout(testNodeRequestTimeout)
		conf.TransportConfig().SetTCPEnabled(true)
		testControllerSearchWithConfig(t, conf)
	})
}

func discoveryTestMessage(addr string, propertyCode protocol.PropertyCode, list []byte) *protocol.Message {
	msg := protocol.NewMessage()
	msg.From.IP = net.ParseIP(addr)
	msg.From.Port = 3610
	msg.SetSEOJ(NodeProfileObjectCode)
	msg.SetDEOJ(NodeProfileObjectCode)
	if propertyCode == NodeProfileClassInstanceListNotification {
		msg.SetESV(protocol.ESVNotification)
	} else {
		msg.SetESV(protocol.ESVReadResponse)
	}
	prop := protocol.NewProperty()
	prop.SetCode(propertyCode)
	prop.SetData(list)
	msg.AddProperty(prop)
	return msg
}

func TestControllerDiscoveryKeepsSupportedInstances(t *testing.T) {
	for _, tc := range []struct {
		name        string
		property    protocol.PropertyCode
		list        []byte
		wantDevices int
		wantNode    bool
	}{
		{"mixed D6", NodeProfileClassSelfNodeInstanceListS, []byte{2, 0x0f, 0x20, 1, 2, 0x91, 1}, 1, true},
		{"mixed D5", NodeProfileClassInstanceListNotification, []byte{3, 0x0e, 0xf0, 1, 2, 0x91, 1, 0x0f, 0x20, 1}, 1, true},
		{"unsupported only", NodeProfileClassSelfNodeInstanceListS, []byte{1, 0x0f, 0x20, 1}, 0, true},
		{"incomplete list", NodeProfileClassSelfNodeInstanceListS, []byte{2, 2, 0x91, 1}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := newController()
			const address = "192.0.2.10"
			err := ctrl.OnMessage(discoveryTestMessage(address, tc.property, tc.list))
			if err != nil {
				t.Fatal(err)
			}
			node, found := ctrl.LookupNode(address)
			if found != tc.wantNode {
				t.Fatalf("node found = %v, want %v", found, tc.wantNode)
			}
			if !found {
				return
			}
			if got := len(node.Profiles()); got != 1 {
				t.Errorf("found %d profiles, want 1", got)
			}
			if got := len(node.Devices()); got != tc.wantDevices {
				t.Errorf("found %d devices, want %d", got, tc.wantDevices)
			}
			if tc.wantDevices > 0 {
				if _, err := node.LookupObject(0x029101); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestControllerDiscoveryConcurrentRegistry(t *testing.T) {
	const count = 16
	ctrl := newController()
	var wg sync.WaitGroup
	for i := range count {
		addr := fmt.Sprintf("192.0.2.%d", i+1)
		for range 2 {
			wg.Go(func() {
				msg := discoveryTestMessage(addr, NodeProfileClassSelfNodeInstanceListS, []byte{1, 2, 0x91, 1})
				if err := ctrl.OnMessage(msg); err != nil {
					t.Error(err)
				}
				ctrl.Nodes()
			})
		}
	}
	wg.Wait()
	nodes := ctrl.Nodes()
	if len(nodes) != count {
		t.Fatalf("found %d nodes, want %d", len(nodes), count)
	}
	nodes[0] = nil
	if ctrl.Nodes()[0] == nil {
		t.Fatal("mutating returned nodes changed the registry")
	}
}
