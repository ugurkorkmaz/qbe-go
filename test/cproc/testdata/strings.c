#include <stdio.h>
#include <string.h>
int main(void) {
    char b[16];
    strcpy(b, "abc");
    strcat(b, "def");
    printf("%s %zu %d\n", b, strlen(b), memcmp(b, "abcdef", 6));
    return 0;
}
