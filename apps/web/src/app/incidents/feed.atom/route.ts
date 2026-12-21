import { connection } from "next/server"
import { atomFeed } from "@/lib/feed"

export async function GET() {
  await connection()
  return atomFeed()
}
