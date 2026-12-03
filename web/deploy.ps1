del D:\Git_personal\E-Wardrobe\backend\internal\webui\dist\*.* 
del D:\Git_personal\E-Wardrobe\backend\internal\webui\dist\assets\*.* 
del D:\Git_personal\E-Wardrobe\backend\internal\webui\dist\assets\ 

npm run build
xcopy D:\Git_personal\E-Wardrobe\web\dist D:\Git_personal\E-Wardrobe\backend\internal\webui\dist /E /Y