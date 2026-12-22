import { useState } from "react";
import { type BladeVariant, getFrozenBladeDataUrl } from "./bladeShader";
import { cn } from "@/lib/utils";

/**
 * Displays an authentic frozen frame rendered from KatanaID's WebGL optical fluted-glass shader
 * with section-specific color palette and spread-out geometry.
 */
export const FrozenBladeImage = ({
  variant = "hero",
  className,
  imgClassName,
}: {
  variant?: BladeVariant;
  className?: string;
  imgClassName?: string;
}) => {
  const [src] = useState<string | null>(() => getFrozenBladeDataUrl(variant));

  if (!src) return null;

  return (
    <div
      aria-hidden="true"
      className={cn("pointer-events-none absolute inset-0 overflow-hidden", className)}
    >
      <img
        src={src}
        alt=""
        className={cn("size-full object-cover object-center", imgClassName)}
      />
    </div>
  );
};
