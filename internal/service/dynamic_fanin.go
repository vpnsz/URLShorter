package service

import (
	"context"
	"sync"
	"time"
)

type UserIDShortName struct {
	UserID    string
	ShortName string
}
type DynamicFanIn struct {
	outChan   chan UserIDShortName
	ctx       context.Context
	cancelFnk context.CancelFunc
	waiter    sync.WaitGroup
}

func NewDynamicFanIn(outCap int) *DynamicFanIn {
	_ctx, _cancelFnk := context.WithCancel(context.Background())
	return &DynamicFanIn{outChan: make(chan UserIDShortName, outCap), ctx: _ctx, cancelFnk: _cancelFnk}
}

func (in *DynamicFanIn) Cancel() {
	// Перед вызовом необходиом дождаться Shutdown() сервера, чтобы быть уверенным в том что в канал outChan никто не пишет
	in.cancelFnk()
	in.waiter.Wait()
	close(in.outChan)
}

func (in *DynamicFanIn) GetWriteChan() (chan<- UserIDShortName, *sync.WaitGroup) {
	in.waiter.Add(1)
	return in.outChan, &in.waiter
}

func (in *DynamicFanIn) waitBuffer(buffer map[string][]string) bool {
	timer := time.NewTimer(time.Second * 2)
	defer timer.Stop()
	for {
		select {
		case <-in.ctx.Done():
			{
				return true
			}
		case value := <-in.outChan:
			{
				buffer[value.UserID] = append(buffer[value.UserID], value.ShortName)
			}
		case <-timer.C:
			{
				return false
			}
		}
	}
}

func (in *DynamicFanIn) RunWaiter(task func(map[string][]string) error) {
	in.waiter.Add(1)
	go func() {
		defer in.waiter.Done()
		var buffer = make(map[string][]string)
		for {
			cancelFlag := in.waitBuffer(buffer)
			if cancelFlag {
				return
			}
			// выполняем операцию с накопленным буффером
			if len(buffer) > 0 {
				task(buffer)
			}
			clear(buffer)
		}
	}()
}
