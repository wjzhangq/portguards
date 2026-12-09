export interface Access {
  id: number
  client_id: string
  client_ip: string
  server_name: string
  port: number
  target_type: 'ip' | 'mac'
  target_value: string
  created_at: string
  last_hit_at: string | null
  expires_at: string
  status: 'active' | 'pending' | 'failed'
  status_reason?: string
  auto_renew: boolean
}

export interface SelfHome {
  ip: string
  mac?: string
  accesses: Access[]
}

export interface SelfServer {
  client_id: string
  client_ip: string
  name: string
}

export interface DenyPort {
  port: number
  mac_only: boolean
}

export interface SelfPorts {
  ip: string
  mac?: string
  ports: DenyPort[]
}
