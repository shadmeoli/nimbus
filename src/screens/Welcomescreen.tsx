/**
 * for navigation between pages you can uncomment the import and
 * its declaration inside the component
 *
 * You can also uncomment the user effect to view notifications
 */
import { useState } from "react";
import { useDropzone } from "react-dropzone";
import { useNavigate } from "react-router-dom";
import Desktop from "../assets/dicon.png";
// import { countReducer } from "../store/homeStore";

interface FileUploadProps {
  className: string;
  setIsValidAppImage: CallableFunction;
}

export function FileUpload(props: FileUploadProps) {
  const { setIsValidAppImage } = props;
  const [merchImage, setMerchImage] = useState<any[]>([]);
  const [appName, setAppName] = useState<string>("");
  // const [appFilePath, setAppFilePath] = useState<string>("")
  const [isAppImage, setIsAppImage] = useState<boolean>(false);

  const { getRootProps, getInputProps } = useDropzone({
    onDrop: (acceptedFiles) => {
      setMerchImage([...merchImage, acceptedFiles[0]]);
      setAppName(acceptedFiles[0].name);
      setIsAppImage(acceptedFiles[0].type.endsWith(".AppImage") ? true : false);
      setIsValidAppImage(() => {
        return isAppImage;
      });

      if (!isAppImage) {
        setAppName("");
        new Notification("Unsupported file", {
          body: "Please upload an AppImage file instead",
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

  return (
    <>
      <div className="w-screen h-screen flex flex-col items-center space-y-4 justify-center font-primary bg-slate-100 ">
        <div className="w-[80%] flex flex-row items-center justify-between space-y-4 p-4 bg-slate-50">
          <FileUpload
            setIsValidAppImage={setShowInstallButton}
            className="dragable h-60 w-60 border-dashed border-2"
          />
          {showInstallButton && (
            <>
              <span className="font-bold text-8xl text-slate-400">&rarr;</span>
              <button>
                <img className="h-60" src={Desktop} alt="" />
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
