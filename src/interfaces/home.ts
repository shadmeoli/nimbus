export interface State {
  counter: number
}

export interface Actions {
  increment: (qty: number) => void
  reset: (qty: number) => void
}


export interface Action {
  type: keyof Actions
  qty: number
}

enum PermissionLevel {
  root = "root",
  user = "user",
}

export interface AppDetails {
  app_name: string;
  app_version: string;
  app_developer: string;
  app_maintainer: string;
  appimage_location: string;
  installed: boolean;
  permission_level: PermissionLevel;
}