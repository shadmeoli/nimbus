/**
 * for navigation between pages you can uncomment the import and
 * its declaration inside the component
 *
 * You can also uncomment the user effect to view notifications
 */
import { useEffect, useState } from "react";
import { useDropzone } from "react-dropzone";
// import { useNavigate } from "react-router-dom";
import Desktop from "../assets/dicon.png";
import Entry from "../assets/entry.png";
// import { countReducer } from "../store/homeStore";
// import { AppImageInstaller } from "../script/Installer";

interface AppData {
  app_name: string;
  appimage_file_location: string;
  appimage_app_icon: string;
}

interface FileUploadProps {
  className: string;
  setIsValidAppImage: CallableFunction;
  appData: CallableFunction;
}

export function FileUpload(props: FileUploadProps) {
  const { setIsValidAppImage, appData } = props;
  const [merchImage, setMerchImage] = useState<any[]>([]);
  const [appName, setAppName] = useState<string>("");
  const [isAppImage, setIsAppImage] = useState<boolean>(false);

  const { getRootProps, getInputProps } = useDropzone({
    onDrop: (acceptedFiles) => {
      setMerchImage([...merchImage, acceptedFiles[0]]);
      setAppName(acceptedFiles[0].name);
      setIsAppImage(true);
      appData({
        appName: appName,
        appimage_app_icon: "",
        appimage_file_location: "",
      });

      setIsValidAppImage(() => {
        return isAppImage;
      });

      if (!isAppImage) {
        setAppName("");
        new Notification("Unsupported file", {
          body: `Please upload an AppImage file instead. ${acceptedFiles[0].type}`,
        });
        setIsValidAppImage(() => true);
      }
      const reader = new FileReader();
      reader.onload = () => {
        const file = reader.result;
        console.log(file);
      };
    },
  });

  return (
    <>
      <div
        draggable={isAppImage}
        className={
          "font-primary flex cursor-pointer items-center justify-center rounded border-4 border-dashed border-slate-500/50 bg-slate-500/10 p-2 transition duration-500 ease-in-out hover:bg-slate-500/40 " +
          props.className
        }
        {...getRootProps()}
      >
        <input type=".AppImage" {...getInputProps()} />
        <p className="font-primary text-sm font-light text-slate-700">
          Select AppImage
        </p>
      </div>
      <h1 className="font-light text-xs">{appName}</h1>
    </>
  );
}

export default function Welcomescreen() {
  // const navigate = useNavigate()
  const [showInstallButton, setShowInstallButton] = useState<boolean>(false);
  const [appData, setAppData] = useState<AppData>({} as AppData);

  function DownloadApp() {
    // const installer = new AppImageInstaller(
    //   appData.app_name,
    //   appData.appimage_file_location,
    //   appData.appimage_app_icon
    // );
    // installer.installAppImage();
  }

  return (
    <>
      <div className="w-screen h-screen flex flex-col items-center space-y-4 justify-center font-primary bg-slate-100 ">
        <div className="w-[80%] flex flex-row items-center justify-between space-y-4 p-4 bg-slate-50">
          <div onDragEnd={DownloadApp} draggable={showInstallButton}>
            {!showInstallButton && (
              <FileUpload
                setIsValidAppImage={setShowInstallButton}
                className="dragable h-60 w-60 border-dashed border-2"
                appData={setAppData}
              />
            )}
            {showInstallButton && (
              <div className="rounded-xl">
                <img
                  draggable={showInstallButton}
                  className="h-40"
                  src={Desktop}
                  alt=""
                />
              </div>
            )}
          </div>
          {showInstallButton && (
            <>
              <span className="font-bold text-8xl text-slate-400">&rarr;</span>
              <button>
                <img
                  draggable={showInstallButton}
                  className="h-60"
                  src={Entry}
                  alt=""
                />
              </button>
            </>
          )}
        </div>
        {showInstallButton && (
          <h1 className="text-light text-sm tracking-wide text-slate-600">
            Drag to install
          </h1>
        )}
      </div>
    </>
  );
}