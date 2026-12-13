import { useSettings } from "@/lib/api/hooks";

export const useTimezone = () => useSettings().data?.preferences.timezone ?? "Asia/Tokyo";
