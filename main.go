package main

import (
	"bufio"
	"crypto/tls"
	"encoding/csv"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gocolly/colly"
)

func main() {
	// --- 1. USER INPUT ---
	reader := bufio.NewReader(os.Stdin)

	// ASK FOR DOMAIN
	fmt.Print("Enter the Domain (e.g. wiki.icelist.is): ")
	allowedDomain, _ := reader.ReadString('\n')
	allowedDomain = strings.TrimSpace(allowedDomain)

	// ASK FOR START URL
	fmt.Print("Enter the Start URL (e.g. https://wiki.icelist.is/index.php?title=Main_Page): ")
	startURL, _ := reader.ReadString('\n')
	startURL = strings.TrimSpace(startURL)

	fmt.Printf("\n🚀 Locked Target: %s\n\n", startURL)

	// --- 2. FILE SETUP ---
	nodeFile, _ := os.Create("nodes.csv")
	defer nodeFile.Close()
	nodeWriter := csv.NewWriter(nodeFile)
	nodeWriter.Write([]string{"Id", "Label", "Type", "Description"})
	defer nodeWriter.Flush()

	edgeFile, _ := os.Create("edges.csv")
	defer edgeFile.Close()
	edgeWriter := csv.NewWriter(edgeFile)
	edgeWriter.Write([]string{"Source", "Target", "Type", "Weight"})
	defer edgeWriter.Flush()

	var mutex sync.Mutex

	// --- 3. COLLY SETUP ---
	c := colly.NewCollector(
		colly.AllowedDomains(allowedDomain),
		colly.Async(true),
	)

	// [SSL FIX]
	c.WithTransport(&http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	})

	// [PROXY] Bright Data Integration
	// Comment out if testing locally
	err := c.SetProxy("http://brd-customer-hl_965ea052-zone-residential_proxy1:a3ls9a0a8r1h@brd.superproxy.io:22225")
	if err != nil {
		log.Fatal("Proxy Setup Error:", err)
	}

	c.Limit(&colly.LimitRule{
		DomainGlob:  "*",
		Parallelism: 2,
		RandomDelay: 1 * time.Second,
	})

	// --- 4. DEBUG LOGGING ---
	c.OnRequest(func(r *colly.Request) {
		fmt.Println("➡️ Visiting:", r.URL)
	})
	
	c.OnError(func(r *colly.Response, err error) {
		fmt.Printf("❌ ERROR on %s: %s\n", r.Request.URL, err)
	})

	// --- 5. SCRAPING LOGIC ---
	c.OnHTML("body", func(e *colly.HTMLElement) {
		currentURL := e.Request.URL.String()

		// A. EXTRACT TITLE
		// Tries ID first, then generic H1
		title := e.DOM.Find("h1#firstHeading").Text()
		if title == "" {
			title = e.DOM.Find("h1").First().Text()
		}
		title = strings.TrimSpace(title)

		// B. EXTRACT DESCRIPTION
		// We use .mw-parser-output (standard Wiki) or fallback to body
		// We use e.DOM here just for text extraction, which is safe
		content := e.DOM.Find(".mw-parser-output")
		if content.Length() == 0 {
			content = e.DOM.Find("#mw-content-text")
		}
		if content.Length() == 0 {
			content = e.DOM.Find("body")
		}

		desc := strings.TrimSpace(content.Find("p").First().Text())
		desc = strings.ReplaceAll(desc, "\n", " ")
		if len(desc) > 200 {
			desc = desc[:200] + "..."
		}

		// SAVE NODE
		mutex.Lock()
		nodeWriter.Write([]string{currentURL, title, "Wiki Page", desc})
		mutex.Unlock()

		// C. EXTRACT LINKS (Fixed Loop)
		// We use e.ForEach (Colly native) instead of content.Find().Each (GoQuery)
		// This avoids the 'undefined: colly.Selection' error
		e.ForEach("a[href]", func(_ int, link *colly.HTMLElement) {
			target := link.Attr("href")
			fullTarget := link.Request.AbsoluteURL(target)

			// FILTER 1: Must be on the same domain
			if strings.Contains(fullTarget, allowedDomain) {
				
				// FILTER 2: IGNORE JUNK (Crucial for index.php sites)
				// We don't want "Edit", "History", "OldID", "Printable", "Special:"
				if !strings.Contains(fullTarget, "action=") && 
				   !strings.Contains(fullTarget, "oldid=") && 
				   !strings.Contains(fullTarget, "printable=") && 
				   !strings.Contains(fullTarget, "Special:") &&
				   !strings.Contains(fullTarget, "#") {

					mutex.Lock()
					edgeWriter.Write([]string{currentURL, fullTarget, "LINKS_TO", "1.0"})
					mutex.Unlock()

					// Visit valid link
					link.Request.Visit(fullTarget)
				}
			}
		})
	})

	// --- 6. START ---
	c.Visit(startURL)
	c.Wait()
	fmt.Println("\n✅ Done!")
}