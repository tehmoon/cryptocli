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

		if down == 3 && power != ReaderMinPowerSize {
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

func (cr *ChannelReader) Read(p []byte) (n int, err error) {
	if cr.crumb == nil {
		return 0, ErrChannelReaderClosed
	}

	if len(cr.crumb) >= len(p) {
		copy(p, cr.crumb[:len(p)])
		cr.crumb = cr.crumb[len(p):]
		return len(p), nil
	}

	for {
		payload, opened := <- cr.c
		if ! opened {
			// if there are more to copy but channel is closed
			if len(cr.crumb) > len(p) {
				// copy everything in the buffer
				copy(p, cr.crumb)
				// truncate the buffer
				cr.crumb = cr.crumb[:len(p)]

				// the rest will be picked up by the same path
				return len(p), nil
			}

			// The buffer is now smaller than what needs to be copied
			copy(p, cr.crumb)
			// save the length of the buffer
			bytesCopied := len(cr.crumb)
			// delete the buffer
			cr.crumb = nil
			return bytesCopied, io.EOF
		}

		cr.crumb = append(cr.crumb, payload...)

		if len(cr.crumb) >= len(p) {
			copy(p, cr.crumb[:len(p)])
			cr.crumb = cr.crumb[len(p):]
			return len(p), nil
		}
	}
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
