package main

import (
    "bytes"
    "fmt"
    "image"
    "log"
    "os"
    "strconv"
    "strings"
    "time"

    "github.com/divan/txqr"
    "github.com/divan/txqr/qr"
    "gocv.io/x/gocv"
)

func main() {
    deviceID := 0
    if len(os.Args) > 1 {
        v, err := strconv.Atoi(os.Args[1])
        if err != nil {
            log.Fatalf("invalid camera index: %v", err)
        }
        deviceID = v
    }

    webcam, err := gocv.OpenVideoCapture(deviceID)
    if err != nil {
        log.Fatalf("open camera %d: %v", deviceID, err)
    }
    defer webcam.Close()

    window := gocv.NewWindow("TXQR Receiver")
    defer window.Close()

    frame := gocv.NewMat()
    defer frame.Close()

    dec := txqr.NewDecoder()
    fmt.Printf("listening on camera %d... press q to quit\n", deviceID)

    for {
        if ok := webcam.Read(&frame); !ok || frame.Empty() {
            log.Println("unable to read frame from camera")
            time.Sleep(100 * time.Millisecond)
            continue
        }

        img, err := frameToImage(frame)
        if err != nil {
            log.Printf("frame decode error: %v", err)
        } else {
            text, err := qr.Decode(img)
            if err == nil && strings.TrimSpace(text) != "" {
                if err := dec.Decode(text); err != nil {
                    log.Printf("frame rejected: %v", err)
                } else if dec.IsCompleted() {
                    fmt.Println("reconstructed:")
                    fmt.Println(dec.Data())
                    return
                } else {
                    fmt.Printf("received frame: progress=%d%%\n", dec.Progress())
                }
            }
        }

        window.IMShow(frame)
        if window.WaitKey(1) >= 0 {
            break
        }
    }
}

func frameToImage(frame gocv.Mat) (image.Image, error) {
    jpgBytes, err := gocv.IMEncode(".jpg", frame)
    if err != nil {
        return nil, err
    }
    img, _, err := image.Decode(bytes.NewReader(jpgBytes))
    if err != nil {
        return nil, err
    }
    return img, nil
}
