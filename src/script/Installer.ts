// this will hold logic to install the AppImage file
import * as fs from "fs";
import * as path from "path";

export class AppImageInstaller {
  appName: string;
  appImagePath: string;
  iconPath: string;

  constructor(appName: string, appImagePath: string, iconPath: string) {
    this.appName = appName;
    this.appImagePath = appImagePath;
    this.iconPath = iconPath;
  }

  createDesktopEntry(): void {
    const desktopEntryContent = `
            [Desktop Entry]
            Type=Application
            Name=${this.appName}
            Exec=${this.appImagePath}
            Icon=${this.iconPath}
            Categories=Utility;Application;
        `;

    const desktopEntryPath = path.join(
      "/usr/share/applications",
      `${this.appName}.desktop`
    );

    fs.writeFileSync(desktopEntryPath, desktopEntryContent);
    console.log(`Desktop entry created: ${desktopEntryPath}`);
  }

  makeAppImageExecutable(): void {
    fs.chmodSync(this.appImagePath, "755");
    console.log(`AppImage made executable: ${this.appImagePath}`);
  }

  installAppImage(): void {
    this.makeAppImageExecutable();
    this.createDesktopEntry();
    console.log("AppImage installation completed successfully.");
  }
}
