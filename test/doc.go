// Package test holds the tests that need more than the root module can
// import. TestBrowser runs the tests of the root package in headless Chrome
// with chromedp, and TestDemo builds cmd/demo with Go and with TinyGo and
// runs each in Chrome (D5, D6). It is a module of its own, so that chromedp
// never reaches a program that imports the driver (D7).
package test
