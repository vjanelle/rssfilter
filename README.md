# rssfilter

Sometimes some rss feeds have very obnoxious inline ads.  It's sometimes jarring to read an article being say.. anti-ai followed by an ad that's all about ai.

The proxy limits upstream RSS responses to 8 MiB. A feed larger than that
returns HTTP 502 instead of being parsed.

Run `make test` for the Go tests. To build the Cloudflare Worker locally,
use Go 1.27.4 and Node.js 24, then run `npm ci` and `npm run build`.
