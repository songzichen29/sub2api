import { apiClient } from '../client'
export interface UserTag {
  id: number
  name: string
  color: string
}

export interface UserTagConfig extends UserTag {
  members: number
  rates: Record<number, number>
}

const path = '/admin/user-tags'

export async function listTags(): Promise<UserTagConfig[]> {
  return (await apiClient.get<UserTagConfig[]>(path)).data
}

export async function saveTag(id: number | null, name: string, color: string): Promise<UserTag> {
  const payload = { name, color }
  if (id === null) return (await apiClient.post<UserTag>(path, payload)).data
  return (await apiClient.put<UserTag>(`${path}/${id}`, payload)).data
}

export async function deleteTag(id: number) {
  await apiClient.delete(`${path}/${id}`)
}

export async function setTagMembers(id: number, userIds: number[], action: 'add' | 'remove') {
  await apiClient.post(`${path}/${id}/members`, { user_ids: userIds, action })
}

export async function setTagRate(id: number, groupId: number, rate: number | null) {
  const url = `${path}/${id}/groups/${groupId}`
  if (rate === null) {
    await apiClient.delete(url)
    return
  }
  await apiClient.put(url, { rate })
}

export interface TagMember {
  id: number
  username: string
  email: string
}

export async function listMembers(id: number) {
  return (await apiClient.get<TagMember[]>(`${path}/${id}/members`)).data
}
