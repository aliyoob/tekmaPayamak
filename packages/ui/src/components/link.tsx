'use client';

import { createContext, createElement, forwardRef, useContext, type AnchorHTMLAttributes, type ComponentType, type ReactNode } from 'react';

/**
 * The link component @tekma/ui renders for every `href` (NavItem, Banner
 * action, KpiCard link, breadcrumbs …). The app passes `next/link` once
 * through <UIProvider link={Link}>; the package itself never imports Next.
 */
export type LinkComponent = ComponentType<AnchorHTMLAttributes<HTMLAnchorElement> & { href: string; children?: ReactNode }>;

const PlainAnchor = forwardRef<HTMLAnchorElement, AnchorHTMLAttributes<HTMLAnchorElement>>(function PlainAnchor(props, ref) {
  return <a ref={ref} {...props} />;
});

const LinkContext = createContext<LinkComponent>(PlainAnchor as LinkComponent);

export function LinkProvider({ component, children }: { component: LinkComponent; children: ReactNode }) {
  return <LinkContext.Provider value={component}>{children}</LinkContext.Provider>;
}

/** The configured link component (a plain <a> outside a provider). */
export function useLinkComponent(): LinkComponent {
  return useContext(LinkContext);
}

/** `<AppLink href="/wallet">` renders the app's router link (next/link in the portal). */
export function AppLink(props: AnchorHTMLAttributes<HTMLAnchorElement> & { href: string }) {
  // The component comes from context (stable per app), not created during render.
  return createElement(useLinkComponent(), props);
}
