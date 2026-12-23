import { useQuery } from '@tanstack/react-query';
import { getMe } from '@/lib/api';
import type { Me } from '@/types';

// useMe returns who is signed in. The admin layout waits for it, so the pages
// inside can count on it.
export function useMe(enabled = true) {
    return useQuery<Me>({ queryKey: ['me'], queryFn: () => getMe().then((r) => r.data), enabled });
}

// useCanChange is false for viewers, who can only look
export const useCanChange = () => useMe().data?.role === 'admin';
