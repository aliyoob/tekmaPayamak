import { notFound } from 'next/navigation';
import { Gallery } from './gallery';

export const metadata = { title: 'گالری طراحی' };

/** /__ui — the design system gallery (development only; 404 in production builds). */
export default function GalleryPage() {
  if (process.env.NODE_ENV === 'production') notFound();
  return <Gallery />;
}
