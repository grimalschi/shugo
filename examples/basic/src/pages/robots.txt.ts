import { page } from "shugo"

// Shugo fills the address of the site in when it serves or exports the site.
export function GET() {
  return `User-agent: *
Allow: /

Sitemap: ${new URL("/sitemap.xml", page.url).href}
`
}
