'use client';

import { useEffect, useState, type ReactNode } from 'react';
import { usePathname } from 'next/navigation';
import Link from 'next/link';
import {
    Activity,
    LayoutDashboard,
    Server,
    AlertTriangle,
    Cpu,
    LogOut,
    Bell,
    Users,
    UserCog,
    Wrench,
    KeyRound,
    Palette,
    Menu,
    X,
} from 'lucide-react';
import { apiErrorMessage, logout } from '@/lib/api';
import { useMe } from '@/lib/useMe';
import ConnectionNotice from '@/components/ConnectionNotice';

const navItems = [
    { href: '/admin', icon: LayoutDashboard, label: 'Dashboard' },
    { href: '/admin/services', icon: Server, label: 'Services' },
    { href: '/admin/incidents', icon: AlertTriangle, label: 'Incidents' },
    { href: '/admin/maintenance', icon: Wrench, label: 'Maintenance' },
    { href: '/admin/agents', icon: Cpu, label: 'Agents' },
    { href: '/admin/settings/alerts', icon: Bell, label: 'Alerts' },
    { href: '/admin/settings/status-page', icon: Palette, label: 'Status page', adminOnly: true },
    { href: '/admin/settings/api-keys', icon: KeyRound, label: 'API keys', adminOnly: true },
    { href: '/admin/users', icon: Users, label: 'Users', adminOnly: true },
    { href: '/admin/account', icon: UserCog, label: 'Account' },
];

export default function AdminLayout({ children }: { children: ReactNode }) {
    const pathname = usePathname();
    const [menuOpen, setMenuOpen] = useState(false); // on phones only
    const [problem, setProblem] = useState('');
    const onLogin = pathname === '/admin/login';
    const { data: user, error, refetch, isFetching } = useMe(!onLogin);

    // Before 0.8 the session was kept here
    useEffect(() => {
        localStorage.removeItem('uptimehub_token');
        localStorage.removeItem('uptimehub_user');
    }, []);

    // Close the menu once a page was picked
    useEffect(() => setMenuOpen(false), [pathname]);

    useEffect(() => {
        if (!menuOpen) return;
        const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setMenuOpen(false); };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [menuOpen]);

    // Don't wrap login page in admin layout
    if (onLogin) return <>{children}</>;

    // Without a session this page is about to go to the sign-in page
    if (!user) {
        const signedOut = (error as { response?: { status?: number } } | null)?.response?.status === 401;
        return (
            <div className="min-h-screen flex items-center justify-center px-6">
                {error && !signedOut ? (
                    <div role="alert" className="glass-card p-8 max-w-md text-center space-y-4">
                        <p className="text-slate-300">{apiErrorMessage(error, 'The UptimeHub server doesn’t answer. Check that it is running.')}</p>
                        <button onClick={() => refetch()} disabled={isFetching} className="btn-primary">{isFetching ? 'Trying...' : 'Try again'}</button>
                    </div>
                ) : (
                    <div role="status" aria-label="Loading" className="w-8 h-8 border-2 border-brand-500 border-t-transparent rounded-full animate-spin" />
                )}
            </div>
        );
    }

    const handleLogout = async () => {
        try {
            await logout();
        } catch (err) {
            setProblem(apiErrorMessage(err, 'You are still signed in: the server doesn’t answer.'));
            return;
        }
        window.location.assign('/admin/login'); // a fresh page forgets everything it has loaded
    };

    return (
        <div className="min-h-screen lg:flex">
            {/* Top bar on phones and tablets */}
            <header className="lg:hidden sticky top-0 z-30 flex items-center justify-between px-4 h-14 bg-slate-900/95 border-b border-slate-800">
                <Link href="/admin" className="flex items-center gap-2 font-bold text-white text-sm">
                    <Activity className="w-5 h-5 text-brand-400" />
                    UptimeHub
                </Link>
                <button
                    onClick={() => setMenuOpen(true)}
                    className="p-2.5 -mr-2.5 text-slate-300 hover:text-white"
                    aria-label="Open menu"
                    aria-expanded={menuOpen}
                    aria-controls="admin-menu"
                >
                    <Menu className="w-5 h-5" />
                </button>
            </header>
            {menuOpen && (
                <div className="lg:hidden fixed inset-0 z-40 bg-black/60" onClick={() => setMenuOpen(false)} aria-hidden="true" />
            )}

            {/* Sidebar */}
            <aside
                id="admin-menu"
                className={`${menuOpen ? 'flex' : 'hidden'} lg:flex fixed lg:sticky inset-y-0 left-0 lg:top-0 z-50 lg:z-auto h-dvh w-64 shrink-0 flex-col bg-slate-900 lg:bg-slate-900/80 border-r border-slate-800 overflow-y-auto`}
            >
                {/* Logo */}
                <div className="p-6 border-b border-slate-800 flex items-center justify-between">
                    <Link href="/admin" className="flex items-center gap-3">
                        <div className="w-9 h-9 bg-gradient-to-br from-brand-500 to-brand-700 rounded-xl flex items-center justify-center">
                            <Activity className="w-4.5 h-4.5 text-white" />
                        </div>
                        <div>
                            <h1 className="font-bold text-white text-sm">UptimeHub</h1>
                            <p className="text-xs text-slate-500">Admin Panel</p>
                        </div>
                    </Link>
                    <button onClick={() => setMenuOpen(false)} className="lg:hidden p-2 -mr-2 text-slate-400 hover:text-white" aria-label="Close menu">
                        <X className="w-5 h-5" />
                    </button>
                </div>

                {/* Navigation */}
                <nav className="flex-1 p-4 space-y-1">
                    {navItems.filter((item) => !item.adminOnly || user.role === 'admin').map((item) => {
                        // Pages below an item (one service) keep it highlighted
                        const isActive = pathname === item.href || (item.href !== '/admin' && pathname.startsWith(`${item.href}/`));
                        return (
                            <Link
                                key={item.href}
                                href={item.href}
                                className={`flex items-center gap-3 px-4 py-2.5 rounded-xl text-sm font-medium transition-all duration-200 ${isActive
                                    ? 'bg-brand-600/20 text-brand-400 border border-brand-500/20'
                                    : 'text-slate-400 hover:text-white hover:bg-slate-800/50'
                                    }`}
                            >
                                <item.icon className="w-4.5 h-4.5" />
                                {item.label}
                            </Link>
                        );
                    })}
                </nav>

                {/* User info + Logout */}
                <div className="p-4 border-t border-slate-800">
                    <div className="flex items-center justify-between px-4 py-2">
                        <div className="min-w-0">
                            <p className="text-sm font-medium text-white truncate">{user.name || user.email}</p>
                            <p className="text-xs text-slate-500 truncate">{user.email}</p>
                            {user.role === 'viewer' && <p className="text-xs text-amber-400/80 mt-0.5">Read-only access</p>}
                        </div>
                        <button
                            onClick={handleLogout}
                            className="p-2 text-slate-400 hover:text-red-400 transition-colors rounded-lg hover:bg-red-500/10"
                            title="Sign out"
                            aria-label="Sign out"
                        >
                            <LogOut className="w-4 h-4" />
                        </button>
                    </div>
                    {problem && <p role="alert" className="px-4 text-xs text-red-400">{problem}</p>}
                    <p className="px-4 pt-1 text-xs text-slate-600">UptimeHub {user.version}</p>
                </div>
            </aside>

            {/* Main Content */}
            <main className="flex-1 min-w-0">
                <div className="p-4 sm:p-6 lg:p-8">
                    <ConnectionNotice />
                    {children}
                </div>
            </main>
        </div>
    );
}
