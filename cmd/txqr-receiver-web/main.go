package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"image"
	"image/png"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	txqrmobile "github.com/divan/txqr/mobile"
	"github.com/divan/txqr/qr"
)

var (
	outFile = flag.String("out", "received.bin", "file to save reconstructed data into")
	port    = flag.Int("port", 1998, "port to listen on")
	tpl     = template.Must(template.New("index").Parse(`<!doctype html>
<html>
<head>
  <meta charset="utf-8" />
  <title>TXQR Receiver</title>
  <style>
    body { font-family: Arial, sans-serif; margin: 2rem; }
    video, img { max-width: 100%; border: 2px solid #333; }
    button { padding: 0.6rem 1rem; margin-top: 1rem; }
  </style>
</head>
<body>
  <h1>TXQR Receiver</h1>
  <p>Camera access is enabled. The page will auto-capture frames until the transfer completes and then save the reconstructed file.</p>
  <video id="video" autoplay playsinline></video>
  <br />
  <button id="toggle">Stop auto capture</button>
  <img id="frame" alt="captured frame" />
  <div id="indicator" style="font-size: 1.2rem; font-weight: bold; margin: 0.5rem 0;">● Waiting</div>
  <div id="counter" style="margin-bottom: 0.5rem;">Frames: 0</div>
  <pre id="status">Waiting...</pre>
  <script>
    const video = document.getElementById('video');
    const frameImg = document.getElementById('frame');
    const status = document.getElementById('status');
    const toggleBtn = document.getElementById('toggle');
    const indicator = document.getElementById('indicator');
    const counter = document.getElementById('counter');

    let autoCaptureActive = false;
    let frameCount = 0;

    function wait(ms) {
      return new Promise(resolve => setTimeout(resolve, ms));
    }

    function updateStatus(text) {
      status.textContent = text;
    }

    async function start() {
      const attempts = [
        { video: true },
        { video: { facingMode: { ideal: 'environment' } } },
        { video: { facingMode: 'user' } },
        { video: { width: { ideal: 640 }, height: { ideal: 480 } } }
      ];

      let lastError;
      for (const attempt of attempts) {
        try {
          const stream = await navigator.mediaDevices.getUserMedia(attempt);
          video.srcObject = stream;
          await video.play();
          updateStatus('Camera ready. Auto-capturing frames...');
          setIndicator('● Ready', '#2e7d32');
          return;
        } catch (err) {
          lastError = err;
        }
      }

      throw new Error('Could not start the camera. Check browser permissions, close other apps using the camera, and try again. Original error: ' + (lastError && lastError.message ? lastError.message : lastError));
    }

    function setIndicator(text, color) {
      indicator.textContent = text;
      indicator.style.color = color;
    }

    async function captureFrame() {
      const canvas = document.createElement('canvas');
      canvas.width = video.videoWidth;
      canvas.height = video.videoHeight;
      const ctx = canvas.getContext('2d');
      ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
      const dataUrl = canvas.toDataURL('image/png');
      frameImg.src = dataUrl;

      frameCount += 1;
      counter.textContent = 'Frames: ' + frameCount;
      setIndicator('● Capturing...', '#666');

      const res = await fetch('/capture', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ image: dataUrl })
      });
      const result = await res.json();
      if (result.completed) {
        setIndicator('● Complete', '#2e7d32');
      } else if (result.error) {
        setIndicator('● Error', '#c62828');
      } else if (result.status && result.status.includes('Frame accepted')) {
        setIndicator('● Valid frame', '#1565c0');
      } else if (result.status && result.status.includes('No valid QR')) {
        setIndicator('● No QR found', '#ef6c00');
      } else {
        setIndicator('● Waiting for valid frame', '#f9a825');
      }
      return result;
    }

    async function startAutoCapture() {
      if (autoCaptureActive) {
        return;
      }
      autoCaptureActive = true;
      toggleBtn.textContent = 'Stop auto capture';
      setIndicator('● Capturing...', '#666');
      while (autoCaptureActive) {
        const result = await captureFrame();
        if (!autoCaptureActive || result.completed) {
          break;
        }
        updateStatus(result.status || 'Scanning...');
        if (result.status && result.status.includes('No valid QR')) {
          await wait(100);
        } else {
          await wait(80);
        }
      }
      if (autoCaptureActive) {
        updateStatus('Transfer complete. File saved.');
      }
    }

    function stopAutoCapture() {
      autoCaptureActive = false;
      toggleBtn.textContent = 'Start auto capture';
      setIndicator('● Stopped', '#666');
    }

    toggleBtn.onclick = () => {
      if (autoCaptureActive) {
        stopAutoCapture();
        updateStatus('Auto capture stopped.');
        return;
      }
      startAutoCapture().catch(err => {
        status.textContent = 'Capture error: ' + err;
      });
    };

    start().then(() => {
      startAutoCapture().catch(err => {
        updateStatus('Capture error: ' + err);
      });
    }).catch(err => {
      updateStatus('Camera error: ' + err);
    });
  </script>
</body>
</html>`))
	dec       = txqrmobile.NewDecoder()
	decoderMu sync.Mutex
	saveMu    sync.Mutex
	savedPath string
)

type captureResponse struct {
	Status    string `json:"status"`
	Progress  int    `json:"progress"`
	Completed bool   `json:"completed"`
	SavedPath string `json:"savedPath,omitempty"`
	Error     string `json:"error,omitempty"`
}

func main() {
	flag.Parse()
	http.HandleFunc("/", serveIndex)
	http.HandleFunc("/capture", handleCapture)

	addr := fmt.Sprintf(":%d", *port)
	fmt.Printf("open http://localhost:%d\n", *port)
	fmt.Printf("receiving data will be saved to %s\n", *outFile)
	log.Fatal(http.ListenAndServe(addr, nil))
}

func serveIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tpl.Execute(w, nil); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func handleCapture(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Image string `json:"image"`
	}
	if err := decodeJSON(r, &payload); err != nil {
		writeCaptureResponse(w, captureResponse{Error: err.Error()}, http.StatusBadRequest)
		return
	}

	img, err := decodeDataURL(payload.Image)
	if err != nil {
		writeCaptureResponse(w, captureResponse{Error: err.Error()}, http.StatusBadRequest)
		return
	}

	text, err := qr.Decode(img)
	if err != nil {
		writeCaptureResponse(w, captureResponse{Status: "No valid QR found"})
		return
	}

	decoderMu.Lock()
	defer decoderMu.Unlock()

	if err := dec.Decode(text); err != nil {
		writeCaptureResponse(w, captureResponse{Status: fmt.Sprintf("Frame rejected: %v", err)})
		return
	}

	if dec.IsCompleted() {
		data := dec.DataBytes()
		path, err := saveCompletedData(data)
		if err != nil {
			writeCaptureResponse(w, captureResponse{Status: fmt.Sprintf("Transfer completed but save failed: %v", err)})
			return
		}
		writeCaptureResponse(w, captureResponse{Status: "Transfer complete. File saved.", Completed: true, SavedPath: path, Progress: 100})
		return
	}

	writeCaptureResponse(w, captureResponse{Status: fmt.Sprintf("Frame accepted. Progress=%d%%", dec.Progress()), Progress: dec.Progress()})
}

func writeCaptureResponse(w http.ResponseWriter, resp captureResponse, statusCode ...int) {
	w.Header().Set("Content-Type", "application/json")
	if len(statusCode) > 0 {
		w.WriteHeader(statusCode[0])
	}
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func saveReceivedData(dir, name string, data []byte) (string, error) {
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func saveCompletedData(data []byte) (string, error) {
	saveMu.Lock()
	defer saveMu.Unlock()

	if savedPath != "" {
		return savedPath, nil
	}

	path := *outFile
	if path == "" {
		path = "received.bin"
	}
	if !filepath.IsAbs(path) {
		path = filepath.Clean(path)
	}
	dir := filepath.Dir(path)
	if dir == "." {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	savedPath = path
	return path, nil
}

func decodeJSON(r *http.Request, dst interface{}) error {
	if r.Body == nil {
		return fmt.Errorf("empty body")
	}
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(dst)
}

func decodeDataURL(dataURL string) (image.Image, error) {
	prefix := "data:image/png;base64,"
	if !strings.HasPrefix(dataURL, prefix) {
		return nil, fmt.Errorf("unsupported image encoding")
	}
	b64 := strings.TrimPrefix(dataURL, prefix)
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(data))
}
