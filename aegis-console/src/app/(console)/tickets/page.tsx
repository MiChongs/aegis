import { redirect } from "next/navigation";
import { legacyTicketsHref } from "@/lib/feedback-routing";

export default async function TicketsPage({
  searchParams
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  redirect(legacyTicketsHref(await searchParams));
}
