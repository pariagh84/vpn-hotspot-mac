int win_open(const char *title, const char *html, const char *id, const unsigned char *png, int len);
void win_run(void);
void win_quit(void);
void win_show(int how); // 0 hides, 1 shows, 2 makes small
void win_eval(char *js);
void win_do(void);
void win_copy(const char *text);
char *win_paste(void);
char *win_pick(int save, const char *name);
void win_fail(const char *title, const char *why);
