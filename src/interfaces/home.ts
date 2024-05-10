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

export enum State {
  staged = "staged",
  draft = "draft",
  installed = "installed",
  unistalled = "uninstalled",
}

export interface Cache {
  app_name: string; // the app image name
  extention: string; // defaulting to app image since that is the only accepted file type
  installation_state: State.staged; // staged will always be the default process unless a user decides to stop the installation and
  // then is will be updated to draft
  __self_distruct: boolean; // a trigger for self distruct batching trigger that will unistall the and clear each
  // reference of the app
  __created_at: Date;
  __updated_at: Date;
}
