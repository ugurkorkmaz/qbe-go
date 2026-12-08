#include <stdio.h>
_Thread_local int t = 5;
static int bump(void) { t += 7; return t; }
int main(void) {
    printf("%d %d\n", t, bump());
    return 0;
}
