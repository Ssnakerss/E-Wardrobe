Remove-Item D:\Git_personal\E-Wardrobe\backend\internal\webui\dist\*.* 
Remove-Item D:\Git_personal\E-Wardrobe\backend\internal\webui\dist\assets\*.* 
Remove-Item D:\Git_personal\E-Wardrobe\backend\internal\webui\dist\assets\ 
npm run build
xcopy D:\Git_personal\E-Wardrobe\web\dist D:\Git_personal\E-Wardrobe\backend\internal\webui\dist /E /Y