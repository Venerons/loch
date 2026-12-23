package interp

import (
	"bufio"
	"bytes"
	"io"
)

// Input is a source of lines that several readers can use: the tasks of a
// program and, in an interactive session, also who reads the entries.
//
// Reading a line may take forever, if it comes from a terminal, and nothing can
// interrupt it: not even the end of the interactive entry that needed it. So the
// line belongs to nobody while it is being read. All those who want one wait for
// the same reading, and when it is completed the first to proceed takes the line;
// the others wait for the next one. This way no line can be lost.
//
// The methods must not be called at the same time by different goroutines.
type Input struct {
	reader *bufio.Reader
	// reading is the line that nobody has taken yet, or nil.
	reading *lineReading
}

// lineReading is the reading of a line, in progress or completed.
type lineReading struct {
	completed chan struct{} // closed at the end of the reading
	line      string        // including the characters that end it
	err       error
}

// NewInput creates an Input that reads from another reader.
func NewInput(reader io.Reader) *Input {
	return &Input{reader: bufio.NewReaderSize(reader, 1<<16)}
}

// ReadLine returns the next line, including the characters that end it. At the
// end of the input it returns io.EOF, together with the last line if nothing
// ends it.
func (i *Input) ReadLine() (string, error) {
	return i.readLine(func(function func()) { function() })
}

// readLine is like ReadLine. If it has to wait for the input, it does so with
// the given function, which must execute the one it receives.
func (i *Input) readLine(wait func(function func())) (string, error) {
	for {
		if i.reading == nil {
			i.reading = i.start()
		}
		reading := i.reading
		select {
		case <-reading.completed:
		default:
			wait(func() { <-reading.completed })
		}
		if i.reading == reading { // nobody has taken the line in the meantime
			i.reading = nil
			return reading.line, reading.err
		}
	}
}

// start begins to read a line.
func (i *Input) start() *lineReading {
	reading := &lineReading{completed: make(chan struct{})}
	read := func() {
		reading.line, reading.err = i.reader.ReadString('\n')
		close(reading.completed)
	}
	// The buffer often contains other lines, unless the input is a terminal: they
	// do not need a goroutine.
	if buffered, _ := i.reader.Peek(i.reader.Buffered()); bytes.IndexByte(buffered, '\n') >= 0 {
		read()
	} else {
		go read()
	}
	return reading
}
