package mysql_local

import (
	"bufio"
	"io"
	"os"
	"time"

	"github.com/fsnotify/fsnotify"
)

type Tailer interface { Run(stop <-chan struct{}, out chan<- string) error }

type InotifyTailer struct { Path string }

type PollTailer struct { Path string; Interval time.Duration }

func (t *InotifyTailer) Run(stop <-chan struct{}, out chan<- string) error {
	file, err := os.Open(t.Path)
	if err != nil { return err }
	defer file.Close()
	file.Seek(0, io.SeekEnd)
	reader := bufio.NewReader(file)
	watcher, err := fsnotify.NewWatcher()
	if err != nil { return err }
	defer watcher.Close()
	if err := watcher.Add(t.Path); err != nil { return err }
	for {
		select {
		case <-stop:
			return nil
		case ev := <-watcher.Events:
			if ev.Op&fsnotify.Write == fsnotify.Write {
				for {
					line, err := reader.ReadString('\n')
					if err == io.EOF { break }
					if err != nil { return err }
					out <- line
				}
			}
		case <-watcher.Errors:
			// ignore
		}
	}
}

func (t *PollTailer) Run(stop <-chan struct{}, out chan<- string) error {
	var file *os.File
	var err error
	open := func() error {
		if file != nil { file.Close() }
		file, err = os.Open(t.Path)
		if err != nil { return err }
		_, err = file.Seek(0, io.SeekEnd)
		return err
	}
	if err = open(); err != nil { return err }
	reader := bufio.NewReader(file)
	for {
		select { case <-stop: return nil; default: }
		line, err := reader.ReadString('\n')
		if err == io.EOF { time.Sleep(t.Interval); continue }
		if err != nil { return err }
		out <- line
	}
}
