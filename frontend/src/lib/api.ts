import axios from 'axios';

// The master serves these pages, so /api is on the same address. Set
// NEXT_PUBLIC_API_URL at build time only to host the pages somewhere else.
const API_URL = process.env.NEXT_PUBLIC_API_URL || '';

// ─── Public API (no auth) ───────────────────────────────────────────

export const publicApi = axios.create({
    baseURL: API_URL,
    headers: { 'Content-Type': 'application/json' },
});

// ─── Admin API (JWT auth) ───────────────────────────────────────────

export const adminApi = axios.create({
    baseURL: API_URL,
    headers: { 'Content-Type': 'application/json' },
});

// Add JWT token to admin requests
adminApi.interceptors.request.use((config) => {
    if (typeof window !== 'undefined') {
        const token = localStorage.getItem('uptimehub_token');
        if (token) {
            config.headers.Authorization = `Bearer ${token}`;
        }
    }
    return config;
});

// Handle 401 responses
adminApi.interceptors.response.use(
    (response) => response,
    (error) => {
        if (error.response?.status === 401 && typeof window !== 'undefined') {
            localStorage.removeItem('uptimehub_token');
            window.location.href = '/admin/login';
        }
        return Promise.reject(error);
    }
);

// ─── API Functions ──────────────────────────────────────────────────

// Public
export const getStatus = () => publicApi.get('/api/status');
export const getServiceHistory = (id: string) => publicApi.get(`/api/status/${id}/history`);
export const getPublicIncidents = () => publicApi.get('/api/incidents');
export const getMaintenance = () => publicApi.get('/api/maintenance');

export const getSite = () => publicApi.get('/api/site');

// Auth
export const login = (email: string, password: string) =>
    publicApi.post('/api/admin/login', { email, password });

export const getSignInOptions = () => publicApi.get('/api/admin/sso');
export const finishSSO = () => publicApi.post('/api/admin/sso/finish');
export const ssoStartUrl = `${API_URL}/api/admin/sso/start`;

// Admin — API keys
export const getApiKeys = () => adminApi.get('/api/admin/api-keys');
export const createApiKey = (data: Record<string, unknown>) => adminApi.post('/api/admin/api-keys', data);
export const deleteApiKey = (id: string) => adminApi.delete(`/api/admin/api-keys/${id}`);

// Admin — How the status page looks
export const updateSite = (data: Record<string, unknown>) => adminApi.put('/api/admin/site', data);
export const uploadLogo = (logo: File) =>
    adminApi.put('/api/admin/site/logo', logo, { headers: { 'Content-Type': logo.type || 'application/octet-stream' } });
export const deleteLogo = () => adminApi.delete('/api/admin/site/logo');
export const getStatusCopy = () => adminApi.get('/api/admin/status-copy');
export const copyStatusNow = () => adminApi.post('/api/admin/status-copy');

// Admin — Services
export const getAdminServices = () => adminApi.get('/api/admin/services');
export const getAdminService = (id: string, hours: number) =>
    adminApi.get(`/api/admin/services/${id}`, { params: { hours } });
export const createService = (data: Record<string, unknown>) =>
    adminApi.post('/api/admin/services', data);
export const updateService = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/services/${id}`, data);
export const deleteService = (id: string) =>
    adminApi.delete(`/api/admin/services/${id}`);

// Admin — Docker containers that nobody is watching
export const getContainers = () => adminApi.get('/api/admin/containers');

// Admin — Agents & Groups
export const getAdminAgents = () => adminApi.get('/api/admin/agents');
export const getAgentGroups = () => adminApi.get('/api/admin/agent-groups');
export const createAgentGroup = (name: string) => adminApi.post('/api/admin/agent-groups', { name });
export const deleteAgentGroup = (id: string) => adminApi.delete(`/api/admin/agent-groups/${id}`);

// Admin — Incidents
export const getAdminIncidents = () => adminApi.get('/api/admin/incidents');
export const createIncident = (data: Record<string, unknown>) =>
    adminApi.post('/api/admin/incidents', data);
export const updateIncident = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/incidents/${id}`, data);

// Admin — Maintenance
export const getAdminMaintenance = () => adminApi.get('/api/admin/maintenance');
export const createMaintenance = (data: Record<string, unknown>) =>
    adminApi.post('/api/admin/maintenance', data);
export const updateMaintenance = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/maintenance/${id}`, data);
export const deleteMaintenance = (id: string) =>
    adminApi.delete(`/api/admin/maintenance/${id}`);

// Admin — Alerts
export const getNotificationChannels = () => adminApi.get('/api/admin/alerts/channels');
export const createNotificationChannel = (data: Record<string, unknown>) =>
    adminApi.post('/api/admin/alerts/channels', data);
export const updateNotificationChannel = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/alerts/channels/${id}`, data);
export const deleteNotificationChannel = (id: string) =>
    adminApi.delete(`/api/admin/alerts/channels/${id}`);
export const testNotificationChannel = (id: string) =>
    adminApi.post(`/api/admin/alerts/channels/${id}/test`);
export const runFireDrill = (serviceId: string) =>
    adminApi.post('/api/admin/alerts/drill', { service_id: serviceId });

// Admin — Users and own account
export const getMe = () => adminApi.get('/api/admin/me');
export const changeMyPassword = (currentPassword: string, newPassword: string) =>
    adminApi.put('/api/admin/me/password', { current_password: currentPassword, new_password: newPassword });
export const getUsers = () => adminApi.get('/api/admin/users');
export const createUser = (data: Record<string, unknown>) => adminApi.post('/api/admin/users', data);
export const updateUser = (id: string, data: Record<string, unknown>) =>
    adminApi.put(`/api/admin/users/${id}`, data);
export const deleteUser = (id: string) => adminApi.delete(`/api/admin/users/${id}`);

// apiErrorMessage turns an API error into a sentence for the UI.
export function apiErrorMessage(err: unknown, fallback = 'Something went wrong'): string {
    const data = (err as { response?: { data?: { error?: string; message?: string } } })?.response?.data;
    if (!data?.error) return fallback;
    return data.message ? `${data.error}. ${data.message}` : data.error;
}
