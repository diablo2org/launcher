Unicode true

####
## Please note: Template replacements don't work in this file. They are provided with default defines like
## mentioned underneath.
## If the keyword is not defined, "wails_tools.nsh" will populate them.
## If they are defined here, "wails_tools.nsh" will not touch them. This allows you to use this project.nsi manually
## from outside of Wails for debugging and development of the installer.
## 
## For development first make a wails nsis build to populate the "wails_tools.nsh":
## > wails build --target windows/amd64 --nsis
## Then you can call makensis on this file with specifying the path to your binary:
## For a AMD64 only installer:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app.exe
## For a ARM64 only installer:
## > makensis -DARG_WAILS_ARM64_BINARY=..\..\bin\app.exe
## For a installer with both architectures:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app-amd64.exe -DARG_WAILS_ARM64_BINARY=..\..\bin\app-arm64.exe
####
## The following information is taken from the wails_tools.nsh file, but they can be overwritten here.
####
## !define INFO_PROJECTNAME    "my-project" # Default "launcher"
## !define INFO_COMPANYNAME    "My Company" # Default "My Company"
## !define INFO_PRODUCTNAME    "My Product Name" # Default "My Product"
## !define INFO_PRODUCTVERSION "1.0.0"     # Default "0.1.0"
## !define INFO_COPYRIGHT      "(c) Now, My Company" # Default "© 2026, My Company"
###
## !define PRODUCT_EXECUTABLE  "Application.exe"      # Default "${INFO_PROJECTNAME}.exe"
## !define UNINST_KEY_NAME     "UninstKeyInRegistry"  # Default "${INFO_COMPANYNAME}${INFO_PRODUCTNAME}"
####
## !define REQUEST_EXECUTION_LEVEL "admin"            # Default "admin"  see also https://nsis.sourceforge.io/Docs/Chapter4.html
## !define WAILS_INSTALL_SCOPE     "user"             # Default "machine" - set to "user" for per-user install ($LOCALAPPDATA) without UAC prompt
####
## Include the wails tools
####
!include "wails_tools.nsh"

# The version as people read it, such as 1.2.3-beta.1, from the Windows
# Taskfile; INFO_PRODUCTVERSION stays numeric, as Windows' numeric version
# fields need. Kept here, not in wails_tools.nsh, which Wails regenerates.
!ifndef INFO_PRODUCTVERSION_TEXT
    !define INFO_PRODUCTVERSION_TEXT "${INFO_PRODUCTVERSION}"
!endif

# The version information for this two must consist of 4 parts
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION_TEXT}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION_TEXT}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

# Enable HiDPI support. https://nsis.sourceforge.io/Reference/ManifestDPIAware
ManifestDPIAware true

!include "MUI.nsh"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
# !define MUI_WELCOMEFINISHPAGE_BITMAP "resources\leftimage.bmp" #Include this to add a bitmap on the left side of the Welcome Page. Must be a size of 164x314
!define MUI_FINISHPAGE_NOAUTOCLOSE # Wait on the INSTFILES page so the user can take a look into the details of the installation steps
!define MUI_ABORTWARNING # This will warn the user if they exit from the installer.
# The finish page starts the launcher (ticked by default), after a first
# install and after a self-update, which runs this same installer.
!define MUI_FINISHPAGE_RUN "$INSTDIR\${PRODUCT_EXECUTABLE}"
!define MUI_FINISHPAGE_RUN_TEXT "Start ${INFO_PRODUCTNAME}"

!insertmacro MUI_PAGE_WELCOME # Welcome to the installer page.
# !insertmacro MUI_PAGE_LICENSE "resources\eula.txt" # Adds a EULA page to the installer
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE dirLeave # Refuse a folder this user can't write to, with a reason.
!insertmacro MUI_PAGE_DIRECTORY # In which folder install page.
!insertmacro MUI_PAGE_INSTFILES # Installing page.
!insertmacro MUI_PAGE_FINISH # Finished installation page.

!insertmacro MUI_UNPAGE_INSTFILES # Uninstalling page

!insertmacro MUI_LANGUAGE "English" # Set the Language of the installer

# Release builds are signed: the launcher and blizzard-legacy-dl before they
# go in, then the uninstaller and this installer as they're written. CI sets
# LAUNCHER_SIGN on tagged builds only, as each signing counts against the
# certificate's monthly allowance; see ../sign.ps1. An unset variable stays as the literal text, so isn't "true".
!if "$%LAUNCHER_SIGN%" == "true"
    !define SIGN 'pwsh -NoProfile -NonInteractive -File "${__FILEDIR__}\..\sign.ps1"'
    !ifdef ARG_WAILS_AMD64_BINARY
        !system '${SIGN} "${ARG_WAILS_AMD64_BINARY}"' = 0
    !endif
    !ifdef ARG_WAILS_ARM64_BINARY
        !system '${SIGN} "${ARG_WAILS_ARM64_BINARY}"' = 0
    !endif
    !ifdef ARG_LEGACY_DL
        !system '${SIGN} "${ARG_LEGACY_DL}"' = 0
    !endif
    !uninstfinalize '${SIGN} "%1"' = 0
    !finalize '${SIGN} "%1"' = 0
!endif

Name "${INFO_PRODUCTNAME}"
OutFile "..\..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe" # Name of the installer's file.
!if "${WAILS_INSTALL_SCOPE}" == "user"
    InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
!else
    InstallDir "$PROGRAMFILES64\${INFO_COMPANYNAME}\${INFO_PRODUCTNAME}"
!endif
ShowInstDetails show # This will always show the installation details.

Function .onInit
   !insertmacro wails.checkArchitecture

   # An update installs where the launcher already is: the folder recorded at the last install (InstallLocation),
   # or, for installs from before that was recorded, the folder of its uninstaller.
   SetRegView 64
   !if "${WAILS_INSTALL_SCOPE}" == "user"
       ReadRegStr $0 HKCU "${UNINST_KEY}" "InstallLocation"
       StrCmp $0 "" 0 +2
       ReadRegStr $0 HKCU "${UNINST_KEY}" "UninstallString"
   !else
       ReadRegStr $0 HKLM "${UNINST_KEY}" "InstallLocation"
       StrCmp $0 "" 0 +2
       ReadRegStr $0 HKLM "${UNINST_KEY}" "UninstallString"
   !endif
   StrCmp $0 "" done
   # UninstallString is "<folder>\uninstall.exe", quoted: drop the quotes, then the file name.
   StrCpy $1 $0 1
   StrCmp $1 '"' 0 +2
   StrCpy $0 $0 "" 1
   StrCpy $1 $0 1 -1
   StrCmp $1 '"' 0 +2
   StrCpy $0 $0 -1
   IfFileExists "$0\*.*" setdir 0
   ${GetParent} $0 $0
   IfFileExists "$0\*.*" setdir done
   setdir:
   StrCpy $INSTDIR $0
   done:
FunctionEnd

# The installer runs without administrator rights, so a folder like Program
# Files used to fail half way with a vague error. Check it on the folder page
# instead and stay there. Not offering to run as administrator on purpose:
# every self-update would then ask for it too.
Function dirLeave
; A machine install runs as administrator, so only a user install checks.
!if "${WAILS_INSTALL_SCOPE}" == "user"
    ClearErrors
    CreateDirectory "$INSTDIR"
    FileOpen $0 "$INSTDIR\install-write-test.tmp" w
    IfErrors 0 writable
    MessageBox MB_OK|MB_ICONEXCLAMATION "This folder needs administrator rights, and ${INFO_PRODUCTNAME} installs without them so its updates never ask:$\r$\n$\r$\n$INSTDIR$\r$\n$\r$\nPick a folder of your own, such as the one suggested at first:$\r$\n$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}" /SD IDOK
    Abort
    writable:
    FileClose $0
    Delete "$INSTDIR\install-write-test.tmp"
!endif
FunctionEnd

Section
    !insertmacro wails.setShellContext

    !insertmacro wails.webview2runtime

    SetOutPath $INSTDIR
    
    !insertmacro wails.files

    # blizzard-legacy-dl installs the base game from Blizzard's CDN; the
    # launcher looks for it beside itself. MIT licensed: its notice ships too.
    !ifdef ARG_LEGACY_DL
        File "/oname=blizzard-legacy-dl.exe" "${ARG_LEGACY_DL}"
        File "/oname=blizzard-legacy-dl-LICENSE.txt" "${ARG_LEGACY_DL_LICENSE}"
    !endif

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    !insertmacro wails.associateFiles
    ; Not wails.associateCustomProtocols: its command leaves the executable's
    ; path unquoted, which breaks under an install path with spaces.
    !insertmacro CUSTOM_PROTOCOL_ASSOCIATE "diablo2org" "Diablo II server link" "$INSTDIR\${PRODUCT_EXECUTABLE},0" "$\"$INSTDIR\${PRODUCT_EXECUTABLE}$\" $\"%1$\""
    
    !insertmacro wails.writeUninstaller

    # Wails' macro writes the numeric version; Installed apps should show the
    # full one. Its SetRegView 64 still applies.
    !if "${WAILS_INSTALL_SCOPE}" == "user"
        WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${INFO_PRODUCTVERSION_TEXT}"
        WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
    !else
        WriteRegStr HKLM "${UNINST_KEY}" "DisplayVersion" "${INFO_PRODUCTVERSION_TEXT}"
        WriteRegStr HKLM "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
    !endif
SectionEnd

# The installer is per-user, but the launcher can still sit in a folder only an
# administrator may change (put there by an installer run as administrator).
# Uninstalling it without admin used to say "Completed" and leave every file,
# so check first: offer to start again as administrator, or stop before
# anything is removed.
Function un.onInit
    # Nothing to check when the folder is already gone.
    IfFileExists "$INSTDIR\*.*" 0 done
    ClearErrors
    FileOpen $0 "$INSTDIR\uninstall-write-test.tmp" w
    IfErrors 0 writable
    UserInfo::GetAccountType
    Pop $1
    StrCmp $1 "Admin" cannotwrite
    MessageBox MB_YESNO|MB_ICONEXCLAMATION "${INFO_PRODUCTNAME} is installed in a folder that needs administrator rights to change:$\r$\n$\r$\n$INSTDIR$\r$\n$\r$\nUninstall as administrator?" /SD IDNO IDNO stopped
    ClearErrors
    ExecShell "runas" "$INSTDIR\uninstall.exe"
    IfErrors 0 +2
    MessageBox MB_OK|MB_ICONEXCLAMATION "The uninstaller couldn't start as administrator, so nothing was removed." /SD IDOK
    Quit
    cannotwrite:
    MessageBox MB_OK|MB_ICONSTOP "${INFO_PRODUCTNAME}'s folder can't be changed, so nothing was removed:$\r$\n$\r$\n$INSTDIR$\r$\n$\r$\nClose ${INFO_PRODUCTNAME} and the game if they're running, then try again." /SD IDOK
    stopped:
    Quit
    writable:
    FileClose $0
    Delete "$INSTDIR\uninstall-write-test.tmp"
    done:
FunctionEnd

Section "uninstall"
    !insertmacro wails.setShellContext

    RMDir /r "$AppData\${PRODUCT_EXECUTABLE}" # Remove the WebView2 DataPath

    RMDir /r $INSTDIR

    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    !insertmacro wails.unassociateFiles
    !insertmacro wails.unassociateCustomProtocols

    !insertmacro wails.deleteUninstaller

    # A file still in use (the launcher or the game running) survives RMDir
    # without an error; say so instead of a plain "Completed".
    IfFileExists "$INSTDIR\*.*" 0 +4
    DetailPrint "Some files couldn't be removed: $INSTDIR"
    SetErrorLevel 1
    MessageBox MB_OK|MB_ICONEXCLAMATION "${INFO_PRODUCTNAME} was uninstalled, but some files couldn't be removed, probably because they were in use. Delete this folder by hand:$\r$\n$\r$\n$INSTDIR" /SD IDOK
SectionEnd
