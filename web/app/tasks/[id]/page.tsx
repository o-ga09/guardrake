import { Chat } from "@/screens/Chat";

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <Chat key={id} taskId={id} />;
}
