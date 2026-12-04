import { origin } from "shugo"

export function GET() {
  return `User-agent: *
Allow: /

Sitemap: ${origin}/sitemap.xml
`
}
