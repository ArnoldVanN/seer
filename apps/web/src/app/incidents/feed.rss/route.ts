import { connection } from "next/server"
import { rssFeed } from "@/lib/feed"

export async function GET() {
  await connection()
  return rssFeed()
}
