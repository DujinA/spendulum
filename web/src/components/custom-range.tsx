import { useId, useState } from "react";

import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import type { DateRange } from "@/lib/periods";

export function CustomRange({ range, onChange }: { range: DateRange; onChange: (change: DateRange) => void }) {
  return (
    <div className="grid grid-cols-2 gap-3">
      <DateField
        label="From"
        date={range.from}
        max={range.to}
        onChange={(from) => {
          onChange({ from });
        }}
      />
      <DateField
        label="To"
        date={range.to}
        min={range.from}
        onChange={(to) => {
          onChange({ to });
        }}
      />
    </div>
  );
}

function DateField({
  label,
  date,
  min,
  max,
  onChange,
}: {
  label: string;
  date: string | undefined;
  min?: string | undefined;
  max?: string | undefined;
  onChange: (date: string | undefined) => void;
}) {
  const id = useId();
  // The text being typed stays in the field until it loses focus, as the year 2026 is 0002, 0020 and 0202 first.
  const [typed, setTyped] = useState<string>();
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type="date"
        className="h-11 text-base"
        value={typed ?? date ?? ""}
        min={min}
        max={max}
        onChange={(event) => {
          const { value } = event.target;
          setTyped(value);
          if (value === "" || value >= "1900") onChange(value || undefined);
        }}
        onBlur={() => {
          setTyped(undefined);
        }}
      />
    </div>
  );
}
