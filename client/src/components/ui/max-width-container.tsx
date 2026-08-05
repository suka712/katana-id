import { cn } from "../../lib/utils";
import React from 'react';

interface Props {
    id?: string;
    className?: string;
    children: React.ReactNode;
}

const MaxWidthWrapper = ({ id, className, children }: Props) => {
    return (
        <section id={id} className={cn(
            "h-full mx-auto w-full max-w-full md:max-w-7xl px-4 md:px-12 lg:px-20",
            className,
        )}>
            {children}
        </section>
    )
};

export default MaxWidthWrapper