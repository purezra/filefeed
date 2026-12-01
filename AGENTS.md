这个项目我要的是便携版的exe，也就是点击即用的exe。

每次打包该exe请直接放在根目录1份也就是 C:\\Users\\Administrator\\FileFeedGo下。

命名方式为 FileFeedGo\_版本号\_打包时间.exe

比如FileFeedGo\_0.0.001\_12010033.exe

版本号第三位现在是三位数字递增，比如0.0.001，0.0.002。

## 版本控制
本仓库使用 Jujutsu (jj)，不要用 git 提交/推送：
- 提交：`jj commit -m "..."`
- 推送：`jj bookmark move main --to @-`，然后 `jj git push`
- 拉取：`jj git fetch`，然后 `jj rebase -o main`

