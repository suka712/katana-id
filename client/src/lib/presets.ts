import { CalendarClockIcon, MapPinIcon, PhoneIcon, BanknoteIcon, Building2Icon, type LucideIcon } from "lucide-react";

export interface Preset {
  id: string;
  name: string;
  Icon: LucideIcon;
  live: boolean;
  description: string;
  example: { input: string; output: string };
}

export const PRESETS: Preset[] = [
  {
    id: "datetime",
    name: "Dates and times",
    Icon: CalendarClockIcon,
    live: true,
    description: "Vietnamese and English phrases resolved against a reference time and time zone, including ranges and durations.",
    example: { input: "thứ 2 tuần sau lúc 3h chiều", output: "ISO 8601 timestamp, +07:00" },
  },
  {
    id: "address_vn",
    name: "Vietnamese addresses",
    Icon: MapPinIcon,
    live: false,
    description: "Street, ward and province, mapped from the pre-2025 province list to the current one.",
    example: { input: "12 Nguyễn Huệ, P. Bến Nghé, Q.1, TP.HCM", output: "street, ward, province" },
  },
  {
    id: "phone",
    name: "Phone numbers",
    Icon: PhoneIcon,
    live: false,
    description: "E.164 format, country and carrier.",
    example: { input: "0912 345 678", output: "+84912345678" },
  },
  {
    id: "money",
    name: "Money",
    Icon: BanknoteIcon,
    live: false,
    description: "Amounts written the way people type them.",
    example: { input: "5 triệu rưỡi", output: "5500000 VND" },
  },
  {
    id: "entity",
    name: "Company names",
    Icon: Building2Icon,
    live: false,
    description: "Different spellings of the same company matched to one record.",
    example: { input: "vinamilk jsc", output: "Vinamilk" },
  },
];
