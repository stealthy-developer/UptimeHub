import type { Metadata } from 'next';
import { Providers } from './providers';
import './globals.css';

export const metadata: Metadata = {
    title: 'UptimeHub — Service Status',
    description: 'Real-time uptime monitoring for your services and APIs',
    alternates: { types: { 'application/atom+xml': '/feed.atom' } },
};

export default function RootLayout({
    children,
}: {
    children: React.ReactNode;
}) {
    return (
        <html lang="en" className="dark">
            <body>
                <Providers>{children}</Providers>
            </body>
        </html>
    );
}
