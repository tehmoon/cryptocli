package main

import (
	"bytes"
	"io"
	"github.com/tehmoon/errors"
)

const (
	ReaderMaxPowerSize uint = 24
	ReaderMinPowerSize uint = 8
)

func ReadBytesSendMessages(r io.Reader, c chan []byte) (error) {
	return ReadBytesStep(r, func(payload []byte) (bool) {
		c <- payload

		return true
	})
}

// Allocate a buffer and read from the reader.
// If the buffer is full, next read will allocate more.
// If the buffer is less than full for 2 times in a row,
// it will allocate less on the next run.
// The callback will pass that buffer. If the callback return false,
// it stops reading and returns EOF
func ReadBytesStep(r io.Reader, cb func([]byte) (bool)) (error) {
	var (
		err error
		i int
		power = ReaderMinPowerSize
		down = 0
	)

	for {
		l := 2 << power
		buff := make([]byte, l)

		i, err = r.Read(buff)
		if err != nil {
			if i != 0 {
				cb(buff[:i])
			}

			break
		}

		cont := cb(buff[:i])
		if ! cont {
			err = io.EOF
			break
		}

		if i >= l && power != ReaderMaxPowerSize {
			power++
			continue
		}

		down++

		if down >= 3 && power != ReaderMinPowerSize {
			power--
			down = 0
		}
	}

	return err
}

// Wrap a channel into a io.ReadCloser
func NewMessageReader(c chan []byte) (io.ReadCloser) {
	reader, writer := io.Pipe()

	go func() {
		defer writer.Close()

		for payload := range c {
			_, err := writer.Write(payload)
			if err != nil {
				// The reader is closed
				return
			}
		}
	}()

	return reader
}

type ChannelReader struct {
	crumb []byte
	c chan []byte
}


// Not thread safe
func NewChannelReader(c chan []byte) (cr *ChannelReader) {
	cr = &ChannelReader{
		crumb: make([]byte, 0),
		c: c,
	}

	return cr
}

// Return what is available, so that live data is not held back.
// Use io.ReadFull to get a full buffer.
func (cr *ChannelReader) Read(p []byte) (n int, err error) {
	if cr.crumb == nil {
		return 0, ErrChannelReaderClosed
	}

	for len(cr.crumb) == 0 {
		payload, opened := <- cr.c
		if ! opened {
			cr.crumb = nil
			return 0, io.EOF
		}

		cr.crumb = append(cr.crumb, payload...)
	}

	n = copy(p, cr.crumb)
	cr.crumb = cr.crumb[n:]

	return n, nil
}

func (cr *ChannelReader) Crumbs() (payload []byte, err error) {
	if cr.crumb == nil {
		return nil, ErrChannelReaderClosed
	}

	crumb := cr.crumb
	cr.crumb = make([]byte, 0)
	return crumb, nil
}

func (cr *ChannelReader) ReadMessage() (payload []byte, err error) {
	if len(cr.crumb) != 0 {
		crumb := cr.crumb
		cr.crumb = make([]byte, 0)
		return crumb, nil
	}

	payload, opened := <- cr.c
	if ! opened {
		return nil, io.EOF
	}

	return payload, nil
}

var ErrChannelReaderClosed = errors.New("Channel reader already closed")

// Return the next line without its new line. The last line does not need one.
func (cr *ChannelReader) ReadLine() (payload []byte, err error) {
	if cr.crumb == nil {
		return nil, ErrChannelReaderClosed
	}

	for {
		i := bytes.IndexByte(cr.crumb, '\n')
		if i >= 0 {
			payload = cr.crumb[:i]
			cr.crumb = cr.crumb[i + 1:]
			return payload, nil
		}

		payload, opened := <- cr.c
		if ! opened {
			if len(cr.crumb) == 0 {
				return nil, io.EOF
			}

			payload = cr.crumb
			cr.crumb = make([]byte, 0)
			return payload, nil
		}

		cr.crumb = append(cr.crumb, payload...)
	}
}

func (cr *ChannelReader) Close() error {
	if cr.crumb == nil {
		return ErrChannelReaderClosed
	}

	DrainChannel(cr.c, nil)
	cr.crumb = nil

	return nil
}
