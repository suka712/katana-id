import { useState } from "react";
import { Loader2Icon, Search, ArrowRight } from "lucide-react";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";

interface QueryInputProps {
  defaultValue?: string;
  onSearch: (query: string) => void;
  /** Disables input + shows spinner on button while a check is running */
  loading?: boolean;
  /** Pulses border to match the scanning cards */
  scanning?: boolean;
  className?: string;
}

export function QueryInput({
  defaultValue = "",
  onSearch,
  loading = false,
  scanning = false,
  className,
}: QueryInputProps) {
  const [value, setValue] = useState(defaultValue);

  const submit = () => {
    const q = value.trim();
    if (!q || loading) return;
    onSearch(q);
  };

  return (
    <div className={cn("relative w-full max-w-2xl", className)}>
      <div
        className={cn(
          "relative flex items-center bg-zinc-900/90 backdrop-blur-xl border border-zinc-800 rounded-full p-2 pl-5 shadow-xl transition-all duration-200 focus-within:border-zinc-600 focus-within:ring-1 focus-within:ring-zinc-700",
          scanning && "border-zinc-600 ring-1 ring-zinc-700"
        )}
      >
        <Search className="w-4 h-4 text-zinc-400 mr-3 shrink-0" />
        <input
          type="text"
          placeholder='I am building Tinder but for Dog lovers called "Ruffle" . . .'
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && submit()}
          disabled={loading}
          className="w-full bg-transparent text-sm text-zinc-100 placeholder:text-zinc-500 outline-none pr-3"
        />
        <Button
          onClick={submit}
          disabled={loading || !value.trim()}
          className={cn(
            "shrink-0 rounded-full px-5 py-2 font-medium text-xs md:text-sm transition-all duration-200 cursor-pointer",
            "bg-white text-zinc-950 hover:bg-zinc-200 shadow-sm",
            "disabled:opacity-40 disabled:cursor-not-allowed"
          )}
        >
          {loading ? (
            <span className="flex items-center gap-2">
              <Loader2Icon className="w-4 h-4 animate-spin" />
              Scanning...
            </span>
          ) : (
            <span className="flex items-center gap-1.5 font-semibold">
              Check
              <ArrowRight className="w-4 h-4" />
            </span>
          )}
        </Button>
      </div>
    </div>
  );
}
