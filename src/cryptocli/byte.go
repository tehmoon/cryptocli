package main

import (
	"sync"
	"github.com/spf13/pflag"
	"io"
	"log"
	"math"
	"github.com/tehmoon/errors"
	"bufio"
	"regexp"
)

func init() {
	MODULELIST.Register("byte", "Byte manipulation module", NewByte)
}

type Byte struct {
	messageSize int
	skipMessages int
	maxMessages int
	delimFlag string
	delimiter *regexp.Regexp
	prepend string
	append string
}

func (m *Byte) Init(in, out chan *Message, global *GlobalFlags) (err error) {
	if m.messageSize > 0 && m.delimFlag != "" {
		return errors.Errorf("Flag %q is mutually exclusive with flag %q\n", "message-size", "delimiter")
	}

	m.delimiter, err = regexp.Compile(m.delimFlag)
	if err != nil {
		return errors.Wrapf(err, "Error parsing flag %q", "delimiter")
	}

	go func(in, out chan *Message) {
		wg := &sync.WaitGroup{}

		init := false
		mc := NewMessageChannel()

		out <- &Message{
			Type: MessageTypeChannel,
			Interface: mc.Callback,
		}

		LOOP: for message := range in {
			switch message.Type {
				case MessageTypeTerminate:
					if ! init {
						mc.Start(nil)
						close(mc.Channel)
					}

					wg.Wait()
					out <- message
					break LOOP
				case MessageTypeChannel:
					cb, ok := message.Interface.(MessageChannelFunc)
					if ok {
						if ! init {
							init = true
						} else {
							mc = NewMessageChannel()

							out <- &Message{
								Type: MessageTypeChannel,
								Interface: mc.Callback,
							}
						}

						wg.Add(1)
						go startByteHandler(m, cb, mc, wg)

						if ! global.MultiStreams {
							if ! init {
								close(mc.Channel)
							}
							wg.Wait()
							out <- &Message{Type: MessageTypeTerminate,}
							break LOOP
						}
					}
			}
		}

		wg.Wait()
		// Last message will signal the closing of the channel
		<- in
		close(out)
	}(in, out)

	return nil
}

// Read from the callback function and return data
// for further processing.
type ByteReaderCallback func() ([]byte, error)

var ByteReaderCallbackFull = func(reader io.Reader, n int) (ByteReaderCallback) {
	return func() ([]byte, error) {
		buff := make([]byte, n)
		n, err := io.ReadFull(reader, buff)
		if n > 0 {
			return buff[:n], nil
		}

		return nil, err
	}
}

var ByteReaderCallbackMessage = func(reader *ChannelReader) (ByteReaderCallback) {
	return func() ([]byte, error) {
		return reader.ReadMessage()
	}
}

var ByteReaderCallbackDelim = func(reader io.Reader, delim *regexp.Regexp) (ByteReaderCallback) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(nil, math.MaxInt)

	// Use a split function to split and advance from the byte stream
	// If there is nothing to match, more data is asked.
	// If there is a match, everything up to and including the match is returned.
	// What is left at the end is returned as is.
	scanner.Split(func(data []byte, atEOF bool) (advance int, token []byte, err error) {
		loc := delim.FindIndex(data)
		if loc != nil && loc[1] > 0 {
			return loc[1], data[:loc[1]], nil
		}

		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}

		return 0, nil, nil
	})

	return func() (data []byte, err error) {
		cont := scanner.Scan()

		if cont {
			data = scanner.Bytes()

			if data == nil {
				data = make([]byte, 0)
			}

			return data, nil
		}

		err = scanner.Err()
		if err == nil {
			err = io.EOF
		}

		return nil, err
	}
}

func startByteHandler(m *Byte, cb MessageChannelFunc, mc *MessageChannel, wg *sync.WaitGroup) {
	defer wg.Done()

	mc.Start(nil)

	_, inc := cb()
	defer DrainChannel(inc, nil)

	outc := mc.Channel
	defer close(outc)

	reader := NewChannelReader(inc)

	var brcb ByteReaderCallback

	if m.delimFlag != "" {
		brcb = ByteReaderCallbackDelim(reader, m.delimiter)
	} else if m.messageSize > 0 {
		brcb = ByteReaderCallbackFull(reader, m.messageSize)
	} else {
		brcb = ByteReaderCallbackMessage(reader)
	}

	skipped := 0
	count := 0

	for {
		payload, err := brcb()
		if err != nil {
			err = errors.Wrapf(err, "Err reading from byte reader")
			log.Println(err.Error())
			break
		}

		if skipped < m.skipMessages {
			skipped++
			continue
		}

		if len(payload) == 0 {
			continue
		}

		payload = append([]byte(m.prepend), payload...)
		payload = append(payload, []byte(m.append)...)

		outc <- payload

		count++
		if m.maxMessages > 0 && count >= m.maxMessages {
			break
		}
	}
}

func NewByte() (Module) {
	return &Byte{}
}

func (m *Byte) SetFlagSet(fs *pflag.FlagSet, args []string) {
	fs.IntVar(&m.messageSize, "message-size", -1, "Split stream into messages of byte length. Mutually exclusive with \"--delimiter\"")
	fs.StringVar(&m.delimFlag, "delimiter", "", "Split stream into messages after each match of the regexp, which is kept. Mutually exclusive with \"--message-size\"")
	fs.IntVar(&m.skipMessages, "skip-messages", 0, "Skip x messages after splitting")
	fs.IntVar(&m.maxMessages, "max-messages", 0, "Stream x messages after skipped messages")
	fs.StringVar(&m.append, "append", "", "Append string to messages")
	fs.StringVar(&m.prepend, "prepend", "", "Prepend string to messages")
}
