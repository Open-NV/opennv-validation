import type { ComponentPropsWithoutRef, ReactNode } from 'react';

export function Corners() {
  return <><i className="corner tl" aria-hidden="true" /><i className="corner tr" aria-hidden="true" /><i className="corner bl" aria-hidden="true" /><i className="corner br" aria-hidden="true" /></>;
}

export function Blueprint({ children, className = '', ...props }: ComponentPropsWithoutRef<'section'> & { children: ReactNode }) {
  return <section className={`blueprint ${className}`.trim()} {...props}><Corners />{children}</section>;
}
