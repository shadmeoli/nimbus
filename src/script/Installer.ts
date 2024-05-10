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
import { AppDetails, Cache, State } from "../interfaces/home";

class Cache {
  public clear(app_name: string): Cache {
    // TODO: clean up the type inferences
    let app_cache_mapping: Cache = {} as Cache;

    // [ ] - locate the file references
    // [ ] - clear all the references
    // [ ] - clear all app based cache.
    return app_cache_mapping;
  }

  // TODO: getting the file that
  public update() {}

  public create() {}
}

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
