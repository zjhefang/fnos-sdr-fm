package main

import (
	"crypto/tls"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed ui sdr_nodes.json radio_nodes.json
var assets embed.FS

var (
	dataDir string
	cfgMu   sync.Mutex
	cfg     Config
)

type Config struct {
	Favorites []int `json:"favorites"`
	Recent    []int `json:"recent"`
}

type Node struct {
	ID      int      `json:"id"`
	Name    string   `json:"name"`
	Station string   `json:"station,omitempty"`
	URL     string   `json:"url"`
	SW      string   `json:"sw,omitempty"`
	Bands   []string `json:"bands,omitempty"`
	Country string   `json:"country,omitempty"`
	Region  string   `json:"region,omitempty"`
	Codec   string   `json:"codec,omitempty"`
	Bitrate int      `json:"bitrate,omitempty"`
	HLS     bool     `json:"hls,omitempty"`
	Tags    string   `json:"tags,omitempty"`
	Group   string   `json:"group,omitempty"`
	MS      int      `json:"ms,omitempty"`
	Kind    string   `json:"kind,omitempty"`
}

var (
	sdrNodes   []Node
	radioNodes []Node
	nodeByID   = map[int]Node{}
	radioByID  = map[int]Node{}
)

var httpClient = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
		MaxIdleConns:          200,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 9 * time.Second,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
	},
}

func loadData() {
	read := func(name string, dst *[]Node) {
		b, err := assets.ReadFile(name)
		if err != nil {
			log.Printf("read %s: %v", name, err)
			return
		}
		if err := json.Unmarshal(b, dst); err != nil {
			log.Printf("parse %s: %v", name, err)
		}
	}
	read("sdr_nodes.json", &sdrNodes)
	read("radio_nodes.json", &radioNodes)
	for _, n := range sdrNodes {
		nodeByID[n.ID] = n
	}
	for _, n := range radioNodes {
		radioByID[n.ID] = n
	}
	log.Printf("loaded %d SDR nodes, %d radio stations", len(sdrNodes), len(radioNodes))
}

func loadConfig() {
	cfg.Favorites = []int{}
	cfg.Recent = []int{}
	b, err := os.ReadFile(filepath.Join(dataDir, "config.json"))
	if err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.Favorites == nil {
		cfg.Favorites = []int{}
	}
	if cfg.Recent == nil {
		cfg.Recent = []int{}
	}
}

func saveConfig() {
	cfgMu.Lock()
	b, _ := json.MarshalIndent(cfg, "", " ")
	cfgMu.Unlock()
	_ = os.MkdirAll(dataDir, 0o755)
	_ = os.WriteFile(filepath.Join(dataDir, "config.json"), b, 0o644)
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_ = json.NewEncoder(w).Encode(v)
}

// ---------------- 测速 ----------------
func measure(rawURL string) int {
	start := time.Now()
	req, err := http.NewRequest("GET", rawURL, nil)
	if err != nil {
		return -1
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) SDRWorld")
	req.Header.Set("Icy-MetaData", "1")
	resp, err := httpClient.Do(req)
	if err != nil {
		return -1
	}
	defer resp.Body.Close()
	buf := make([]byte, 512)
	_, _ = io.ReadFull(resp.Body, buf)
	return int(time.Since(start).Milliseconds())
}

func pingHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string `json:"kind"`
		IDs  []int  `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	if len(body.IDs) > 60 {
		body.IDs = body.IDs[:60]
	}
	src := nodeByID
	if body.Kind == "radio" {
		src = radioByID
	}
	out := map[int]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 24)
	for _, id := range body.IDs {
		n, ok := src[id]
		if !ok {
			continue
		}
		wg.Add(1)
		go func(id int, u string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ms := measure(u)
			mu.Lock()
			out[id] = ms
			mu.Unlock()
		}(id, n.URL)
	}
	wg.Wait()
	writeJSON(w, out)
}

// ---------------- 转流代理（解决 CORS / Referer 限制） ----------------
func proxyHandler(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("u")
	if target == "" {
		http.Error(w, "missing u", 400)
		return
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		http.Error(w, "bad url", 400)
		return
	}
	req, err := http.NewRequest("GET", target, nil)
	if err != nil {
		http.Error(w, "bad request", 502)
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120 Safari/537.36")
	req.Header.Set("Referer", u.Scheme+"://"+u.Host+"/")
	req.Header.Set("Origin", u.Scheme+"://"+u.Host)
	req.Header.Set("Accept", "*/*")
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.Error(w, "upstream fail", 502)
		return
	}
	defer resp.Body.Close()

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	isM3U8 := strings.Contains(ct, "mpegurl") || strings.HasSuffix(strings.ToLower(u.Path), ".m3u8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if isM3U8 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		lines := strings.Split(string(data), "\n")
		base := *u
		var out []string
		for _, line := range lines {
			s := strings.TrimSpace(line)
			if s == "" {
				continue
			}
			if strings.HasPrefix(s, "#") {
				out = append(out, line)
				continue
			}
			abs := s
			if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
				ref, perr := url.Parse(s)
				if perr == nil {
					abs = base.ResolveReference(ref).String()
				}
			}
			out = append(out, "/p?u="+url.QueryEscape(abs))
		}
		body := strings.Join(out, "\n") + "\n"
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = io.WriteString(w, body)
		return
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-cache")
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		w.Header().Set("Content-Range", cr)
	}
	if ar := resp.Header.Get("Accept-Ranges"); ar != "" {
		w.Header().Set("Accept-Ranges", ar)
	}
	w.WriteHeader(resp.StatusCode)
	buf := make([]byte, 16*1024)
	flusher, _ := w.(http.Flusher)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// ---------------- 静态资源 ----------------
func indexHandler(w http.ResponseWriter, r *http.Request) {
	b, err := assets.ReadFile("ui/index.html")
	if err != nil {
		http.Error(w, "ui missing", 500)
		return
	}
	html := strings.Replace(string(b), "<head>", "<head>\n<script>window.SDR_MODE='web';</script>", 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.WriteString(w, html)
}

func staticHandler(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" {
		indexHandler(w, r)
		return
	}
	b, err := assets.ReadFile(p)
	if err != nil {
		if b2, err2 := assets.ReadFile("ui/" + p); err2 == nil {
			b, err = b2, nil
		}
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasSuffix(p, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case strings.HasSuffix(p, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(p, ".png"):
		w.Header().Set("Content-Type", "image/png")
	}
	w.Header().Set("Cache-Control", "max-age=3600")
	_, _ = w.Write(b)
}

func apiHandler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/nodes":
		writeJSON(w, sdrNodes)
	case "/api/radio":
		writeJSON(w, radioNodes)
	case "/api/config":
		cfgMu.Lock()
		c := Config{Favorites: append([]int{}, cfg.Favorites...), Recent: append([]int{}, cfg.Recent...)}
		cfgMu.Unlock()
		writeJSON(w, c)
	case "/api/fav":
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		cfgMu.Lock()
		found := -1
		for i, v := range cfg.Favorites {
			if v == id {
				found = i
				break
			}
		}
		if found >= 0 {
			cfg.Favorites = append(cfg.Favorites[:found], cfg.Favorites[found+1:]...)
		} else {
			cfg.Favorites = append([]int{id}, cfg.Favorites...)
			if len(cfg.Favorites) > 500 {
				cfg.Favorites = cfg.Favorites[:500]
			}
		}
		out := append([]int{}, cfg.Favorites...)
		cfgMu.Unlock()
		saveConfig()
		writeJSON(w, map[string]interface{}{"ok": true, "favorites": out})
	case "/api/recent":
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		cfgMu.Lock()
		var rec []int
		for _, v := range cfg.Recent {
			if v != id {
				rec = append(rec, v)
			}
		}
		cfg.Recent = append([]int{id}, rec...)
		if len(cfg.Recent) > 50 {
			cfg.Recent = cfg.Recent[:50]
		}
		cfgMu.Unlock()
		saveConfig()
		writeJSON(w, map[string]interface{}{"ok": true})
	case "/api/health":
		writeJSON(w, map[string]interface{}{"ok": true, "sdr": len(sdrNodes), "radio": len(radioNodes)})
	case "/api/ping":
		pingHandler(w, r)
	default:
		http.NotFound(w, r)
	}
}

func main() {
	port := flag.Int("port", 8088, "listen port")
	data := flag.String("data", "./data", "data directory")
	flag.Parse()
	dataDir = *data
	loadData()
	loadConfig()

	mux := http.NewServeMux()
	mux.HandleFunc("/", staticHandler)
	mux.HandleFunc("/api/", apiHandler)
	mux.HandleFunc("/p", proxyHandler)

	addr := fmt.Sprintf("0.0.0.0:%d", *port)
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("SDR World server listening on %s (data: %s)", addr, dataDir)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
