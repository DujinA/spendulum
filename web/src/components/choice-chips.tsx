import { useId } from "react";

import { cn } from "@/lib/utils";

export interface Choice<T> {
  value: T;
  label: string;
}

export function ChoiceChips<T>({
  choices,
  picked,
  className,
  chipClassName,
  onPick,
}: {
  choices: Choice<T>[];
  picked: T;
  className?: string;
  chipClassName?: string;
  onPick: (value: T) => void;
}) {
  const name = useId();
  return (
    <div className={cn("flex gap-2", className)}>
      {choices.map(({ value, label }) => (
        <label
          key={label}
          className={cn(
            "flex h-11 cursor-pointer items-center justify-center rounded-full border text-sm",
            "has-checked:border-primary has-checked:text-primary has-checked:font-semibold has-focus-visible:ring-ring/50 has-focus-visible:ring-[3px]",
            chipClassName,
          )}
        >
          <input
            type="radio"
            name={name}
            className="sr-only"
            checked={value === picked}
            onChange={() => {
              onPick(value);
            }}
          />
          {label}
        </label>
      ))}
    </div>
  );
}
