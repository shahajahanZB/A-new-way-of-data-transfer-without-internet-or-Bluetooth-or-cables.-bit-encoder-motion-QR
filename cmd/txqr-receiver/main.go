package main

import (
    "fmt"
    "image"
    "image/gif"
    "log"
    "os"
    "path/filepath"
    "sort"
    "strings"

    "github.com/divan/txqr"
    "github.com/divan/txqr/qr"
)

func main() {
    if len(os.Args) != 2 {
        fmt.Fprintf(os.Stderr, "Usage: %s <frames-dir-or-file>\n", os.Args[0])
        os.Exit(2)
    }

    input := os.Args[1]
    frames, err := loadFrames(input)
    if err != nil {
        log.Fatal(err)
    }

    dec := txqr.NewDecoder()

    for _, frame := range frames {
        text, err := qr.Decode(frame)
        if err != nil {
            log.Printf("skip frame: %v", err)
            continue
        }

        if strings.TrimSpace(text) == "" {
            continue
        }

        if err := dec.Decode(text); err != nil {
            log.Printf("frame rejected: %v", err)
            continue
        }

        if dec.IsCompleted() {
            fmt.Println("reconstructed:")
            fmt.Println(dec.Data())
            return
        }
    }

    fmt.Println("not completed")
}

func loadFrames(input string) ([]image.Image, error) {
    info, err := os.Stat(input)
    if err != nil {
        return nil, err
    }

    if info.IsDir() {
        files, err := readFrameFiles(input)
        if err != nil {
            return nil, err
        }

        var frames []image.Image
        for _, path := range files {
            img, err := loadImage(path)
            if err != nil {
                log.Printf("skip %s: %v", path, err)
                continue
            }
            frames = append(frames, img)
        }
        return frames, nil
    }

    if strings.HasSuffix(strings.ToLower(input), ".gif") {
        return loadGifFrames(input)
    }

    img, err := loadImage(input)
    if err != nil {
        return nil, err
    }
    return []image.Image{img}, nil
}

func readFrameFiles(dir string) ([]string, error) {
    entries, err := os.ReadDir(dir)
    if err != nil {
        return nil, err
    }

    var files []string
    for _, entry := range entries {
        if entry.IsDir() {
            continue
        }
        name := entry.Name()
        if strings.HasSuffix(strings.ToLower(name), ".png") || strings.HasSuffix(strings.ToLower(name), ".jpg") || strings.HasSuffix(strings.ToLower(name), ".jpeg") {
            files = append(files, filepath.Join(dir, name))
        }
    }

    sort.Strings(files)
    return files, nil
}

func loadImage(path string) (image.Image, error) {
    f, err := os.Open(path)
    if err != nil {
        return nil, err
    }
    defer f.Close()

    img, _, err := image.Decode(f)
    if err != nil {
        return nil, err
    }
    return img, nil
}

func loadGifFrames(path string) ([]image.Image, error) {
    f, err := os.Open(path)
    if err != nil {
        return nil, err
    }
    defer f.Close()

    g, err := gif.DecodeAll(f)
    if err != nil {
        return nil, err
    }

    frames := make([]image.Image, 0, len(g.Image))
    for _, img := range g.Image {
        frames = append(frames, img)
    }
    return frames, nil
}
