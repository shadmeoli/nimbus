/**
 *
 * TODO: I am aiming to use the OS module for the Appimage installation and
 * communicating with the file system.
 *
 * Features to be implemented:
 *      - [ ] Extract the AppImage File based on the location of the file
 *      - [ ] Output the of the AppImage to a temporary cache in the .config folder
 *      - [ ] Install the app on installation invocation
 *      - [ ] Add an option unsinstall the app or also cancle install which will
 *              clean the cache
 */
import { $ } from "bun";

import { readFile, writeFile } from "fs";
import { AppDetails } from "../interfaces/home";

enum State {
  staged = "staged",
  draft = "draft",
  installed = "installed",
  unistalled = "uninstalled",
}

interface Cache {
  app_name: string; // the app image name
  extention: string; // defaulting to app image since that is the only accepted file type
  installation_state: State.staged; // staged will always be the default process unless a user decides to stop the installation and
  // then is will be updated to draft
  __created_at: Date;
  __updated_at: Date;
}

// class Cache {

// }

// export class AppImageHandler {
//   public installApp() {}

//   public StageApp() {}

//   public unistallApp(packet: AppDetails): boolean {
//     return true;
//   }

//   public appEntryConfig(packet: AppDetails): boolean {
//     return false;
//   }
// }
