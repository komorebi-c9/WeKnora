import { get, post, put, del } from '../../utils/request'

export type KBUserRole = 'viewer' | 'editor' | 'owner'

export interface KBUserGrant {
  id: string
  knowledge_base_id: string
  user_id: string
  username: string
  email: string
  avatar?: string
  role: KBUserRole
  granted_by_user_id?: string
  granted_by_username?: string
  created_at: string
}

interface ApiResponse<T> {
  success: boolean
  data?: T
  message?: string
}

function unwrap<T>(response: unknown, fallback: T): ApiResponse<T> {
  const result = response as ApiResponse<T>
  return result && typeof result === 'object' ? result : { success: false, data: fallback, message: 'Invalid response' }
}

export async function listKBUserGrants(kbId: string): Promise<ApiResponse<KBUserGrant[]>> {
  try {
    return unwrap(await get(`/api/v1/knowledge-bases/${kbId}/user-grants`), [])
  } catch (error: any) {
    return { success: false, message: error?.message || 'Failed to list user grants' }
  }
}

export async function createKBUserGrant(
  kbId: string,
  req: { user_id: string; role: KBUserRole },
): Promise<ApiResponse<KBUserGrant>> {
  try {
    return unwrap(await post(`/api/v1/knowledge-bases/${kbId}/user-grants`, req), {} as KBUserGrant)
  } catch (error: any) {
    return { success: false, message: error?.message || 'Failed to create user grant' }
  }
}

export async function updateKBUserGrant(
  kbId: string,
  grantId: string,
  req: { role: KBUserRole },
): Promise<ApiResponse<void>> {
  try {
    return unwrap(await put(`/api/v1/knowledge-bases/${kbId}/user-grants/${grantId}`, req), undefined as void)
  } catch (error: any) {
    return { success: false, message: error?.message || 'Failed to update user grant' }
  }
}

export async function deleteKBUserGrant(kbId: string, grantId: string): Promise<ApiResponse<void>> {
  try {
    return unwrap(await del(`/api/v1/knowledge-bases/${kbId}/user-grants/${grantId}`), undefined as void)
  } catch (error: any) {
    return { success: false, message: error?.message || 'Failed to delete user grant' }
  }
}
